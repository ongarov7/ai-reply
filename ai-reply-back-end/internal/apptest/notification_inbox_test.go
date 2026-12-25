package apptest

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/push"
	"github.com/aireply/ai-reply-back-end/migrations"
)

const inboxPath = "/api/v1/me/notifications"

func (h *harness) inbox(s session, query string) domain.InboxPage {
	h.t.Helper()
	res := h.do(http.MethodGet, inboxPath+query, nil, h.auth(s.access))
	var page domain.InboxPage
	if err := json.Unmarshal(res.raw, &page); err != nil || res.status != 200 || page.Items == nil || len(res.body) != 3 ||
		res.header.Get("Cache-Control") != "no-store" {
		h.t.Fatalf("invalid inbox page: %d %s (%v)", res.status, res.raw, err)
	}
	return page
}

func TestInboxPaginationIsolationAndReadThrough(t *testing.T) {
	h := newHarness(t)
	a, b := h.signIn("inbox-a@example.com"), h.signIn("inbox-b@example.com")
	headers, foreign := h.auth(a.access), h.auth(b.access)
	if h.do(http.MethodGet, "/api/v1/config", nil, nil).body["features"].(map[string]any)["notification_inbox"] != true {
		t.Fatal("missing feature flag")
	}
	if page := h.inbox(a, ""); len(page.Items) != 0 || page.NextCursor != nil || page.UnreadCount != 0 {
		t.Fatalf("empty page: %+v", page)
	}
	h.mustRegister(installation(installID(8101), "ios", fcmToken(8101)), a.access)
	var ids []string
	for _, key := range []string{"old", "middle", "top"} {
		n := accountNotice(a.userID, key)
		n.Link = ""
		n.Data = map[string]string{"extra": "private-metadata"}
		n.Params = map[string]string{"internal": "secret"}
		r, err := h.notify.NotifyUser(context.Background(), n)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.NotificationID)
		h.tick() // The fake clock intentionally never moves.
	}
	page := h.inbox(a, "?limit=2")
	if len(page.Items) != 2 || page.NextCursor == nil || page.UnreadCount != 3 ||
		page.Items[0].ID != ids[2] || page.Items[1].ID != ids[1] || !page.Items[0].CreatedAt.Equal(page.Items[1].CreatedAt) {
		t.Fatalf("first page: %+v", page)
	}
	detail := inboxPath + "/" + ids[2]
	item := h.do(http.MethodGet, detail, nil, headers)
	if item.status != 200 || len(item.body) != 8 || item.str("id") != ids[2] || item.str("title") != "Тіркелгі" ||
		item.str("category") != "account" || item.str("type") != "account_notice" || item.str("body") == "" ||
		!strings.Contains(string(item.raw), `"link":null`) || !strings.Contains(string(item.raw), `"read_at":null`) ||
		item.str("created_at") != h.pushClock.Now().Format(time.RFC3339Nano) {
		t.Fatalf("item or projected fields: %s", item.raw)
	}
	through := map[string]string{"through_id": ids[2]}
	for _, req := range []struct {
		verb, path string
		body       any
	}{
		{http.MethodGet, detail, nil}, {http.MethodPost, detail + "/read", nil}, {http.MethodPost, inboxPath + "/read-all", through},
	} {
		mustStatus(t, h.do(req.verb, req.path, req.body, nil), 401, "UNAUTHORIZED")
		mustStatus(t, h.do(req.verb, req.path, req.body, foreign), 404, "NOT_FOUND")
	}
	mustStatus(t, h.do(http.MethodGet, inboxPath, nil, nil), 401, "UNAUTHORIZED")
	for _, q := range []string{"?limit=0", "?limit=101", "?limit=4&limit=5", "?limit=abc", "?cursor=oops", "?cursor="} {
		mustStatus(t, h.do(http.MethodGet, inboxPath+q, nil, headers), 400, "INVALID_REQUEST")
	}
	mustStatus(t, h.do(http.MethodPost, inboxPath+"/read-all", map[string]string{}, headers), 400, "INVALID_REQUEST")
	mustStatus(t, h.do(http.MethodGet, inboxPath+"?cursor="+*page.NextCursor, nil, foreign), 400, "INVALID_REQUEST")
	if p := h.inbox(b, ""); p.UnreadCount != 0 || len(p.Items) != 0 {
		t.Fatal("another account saw the inbox")
	}
	// A new message appears while the sheet with Read All is open.
	fresh := h.notifyUser(a.userID, "fresh")
	h.tick()
	next := h.inbox(a, "?limit=2&cursor="+*page.NextCursor)
	if next.UnreadCount != 4 || next.NextCursor != nil || len(next.Items) != 1 || next.Items[0].ID != ids[0] {
		t.Fatalf("unstable cursor: %+v", next)
	}
	for range 2 {
		r := h.do(http.MethodPost, inboxPath+"/read-all", through, headers)
		if r.status != 200 || r.num("unread_count") != 1 {
			t.Fatalf("read through: %s", r.raw)
		}
		h.pushClock.Advance(time.Second)
	}
	if p := h.inbox(a, ""); p.Items[0].ID != fresh.NotificationID || p.Items[0].ReadAt != nil || p.Items[1].ReadAt == nil ||
		!p.Items[1].ReadAt.Equal(page.Items[0].CreatedAt) || p.UnreadCount != 1 {
		t.Fatalf("read boundary: %+v", p)
	}
	for range 2 {
		r := h.do(http.MethodPost, inboxPath+"/"+fresh.NotificationID+"/read", nil, headers)
		if r.status != 200 || r.body["unread_count"] != float64(0) {
			t.Fatalf("read: %s", r.raw)
		}
	}
	if h.scalar("SELECT COUNT(*) FROM notification_deliveries WHERE opened_at IS NOT NULL") != 0 {
		t.Fatal("reading inflated open statistics")
	}
}

func TestInboxCommitPrecedesProviderAndSurvivesLostPush(t *testing.T) {
	h := newHarness(t)
	user := h.signIn("inbox-loss@example.com")
	h.mustRegister(installation(installID(8102), "ios", fcmToken(8102)), user.access)
	n := h.notifyUser(user.userID, "lost")
	if p := h.inbox(user, ""); len(p.Items) > 0 {
		t.Fatal("queue alone published a message")
	}
	h.exec(`CREATE TRIGGER block_inbox BEFORE INSERT ON notification_inbox BEGIN SELECT RAISE(ABORT,'test'); END`)
	h.tick()
	if len(h.push.messages()) != 0 || h.text("SELECT status FROM notification_deliveries") != "retrying" {
		t.Fatal("provider call escaped failed commit")
	}
	h.exec("DROP TRIGGER block_inbox")
	var visible atomic.Bool
	h.push.whenSending(func() {
		var count int
		err := h.db.Reader().QueryRow("SELECT count(*) FROM notification_inbox WHERE user_id=? AND id=?", user.userID, n.NotificationID).Scan(&count)
		visible.Store(err == nil && count == 1)
	})
	h.push.respond(push.Result{Outcome: push.Retry, Code: "UNAVAILABLE"}, push.Result{Outcome: push.InvalidToken, Code: "UNREGISTERED"})
	h.pushClock.Advance(time.Minute)
	h.tick()
	if !visible.Load() {
		t.Fatal("missing snapshot at provider call")
	}
	p := h.inbox(user, "")
	if len(p.Items) != 1 || p.UnreadCount != 1 || p.Items[0].ID != n.NotificationID || *p.Items[0].Link != "aireply://settings" {
		t.Fatalf("retrying: %+v", p)
	}
	mustStatus(t, h.do(http.MethodPost, inboxPath+"/"+n.NotificationID+"/read", nil, h.auth(user.access)), 200, "")
	h.pushClock.Advance(time.Minute)
	restarted := notifications.New(notifications.Deps{Repo: h.store, Provider: h.push, Installations: h.installations, Config: h.cfg.Push, Log: discardLog(), Clock: h.pushClock})
	restarted.Tick(context.Background())
	msgs := h.push.messages()
	if len(msgs) != 2 || msgs[0].msg.Data["did"] != msgs[1].msg.Data["did"] || msgs[1].msg.Data["nid"] != n.NotificationID ||
		msgs[0].msg.CollapseID != n.NotificationID || msgs[1].msg.CollapseID != n.NotificationID || msgs[1].msg.TTL >= msgs[0].msg.TTL ||
		h.text("SELECT push_status FROM app_installations") != "invalid" {
		t.Fatalf("retry payload or token: %+v", msgs)
	}
	if p := h.inbox(user, ""); len(p.Items) != 1 || p.Items[0].ReadAt == nil || p.UnreadCount != 0 {
		t.Fatalf("retry duplicated or reset state: %+v", p)
	}
}

func TestInboxCampaignHasOnePublicIDAndOneReadPerAccount(t *testing.T) {
	h := newHarness(t)
	a, b := h.signIn("id-a@example.com"), h.signIn("id-b@example.com")
	h.optInMarketing(a.access)
	h.optInMarketing(b.access)
	old := installation(installID(8103), "ios", fcmToken(8103))
	old["locale"] = "en"
	h.mustRegister(old, a.access)
	h.pushClock.Advance(time.Minute)
	h.mustRegister(installation(installID(8104), "android", fcmToken(8104)), a.access)
	h.mustRegister(installation(installID(8105), "ios", fcmToken(8105)), b.access)
	headers := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	adminPath := "/api/v1/admin/notifications/campaigns"
	res := h.do(http.MethodPost, adminPath, campaignBody(map[string]any{"send": true}), withKey(headers, "inbox-campaign-0001"))
	mustStatus(t, res, 201, "")
	h.tick()
	first, second := h.inbox(a, ""), h.inbox(b, "")
	if len(first.Items) != 1 || len(second.Items) != 1 || first.Items[0].ID == second.Items[0].ID || len(h.push.messages()) != 3 {
		t.Fatalf("recipient IDs: %+v %+v", first, second)
	}
	deliveries := map[string]bool{}
	for _, sent := range h.push.messages() {
		item := first.Items[0]
		if sent.token == fcmToken(8105) {
			item = second.Items[0]
		}
		if deliveries[sent.msg.Data["did"]] || sent.msg.Data["did"] == "" || sent.msg.Data["nid"] != item.ID || sent.msg.CollapseID != item.ID ||
			sent.msg.Title != "Жаңалық" || sent.msg.Title != item.Title || sent.msg.Body != item.Body || sent.msg.Data["link"] != *item.Link {
			t.Fatalf("message mismatch: %+v vs %+v", sent, item)
		}
		deliveries[sent.msg.Data["did"]] = true
	}
	path := inboxPath + "/" + first.Items[0].ID
	mustStatus(t, h.do(http.MethodGet, path, nil, h.auth(b.access)), 404, "NOT_FOUND")
	for range 2 {
		mustStatus(t, h.do(http.MethodPost, path+"/read", nil, h.auth(a.access)), 200, "")
	}
	report := h.do(http.MethodGet, adminPath+"/"+res.str("id"), nil, headers)
	if report.num("stats", "read") != 1 || report.num("stats", "opened") != 0 || report.num("stats", "provider_accepted") != 3 || h.inbox(b, "").UnreadCount != 1 {
		t.Fatalf("distinct read and delivery metrics: %s", report.raw)
	}
	if err := h.store.DeleteUserAccount(context.Background(), a.userID, h.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if h.scalar("SELECT count(*) FROM notification_inbox WHERE user_id=?", a.userID) != 0 || len(h.inbox(b, "").Items) != 1 {
		t.Fatal("account deletion affected the wrong history")
	}
	h.pushClock.Advance(400 * 24 * time.Hour)
	h.notify.Retain(context.Background())
	if h.scalar("SELECT count(*) FROM notification_inbox") != 0 || h.scalar("SELECT inbox_reads FROM notification_campaigns WHERE id=?", res.str("id")) != 1 {
		t.Fatal("retention must prune account data but preserve anonymous counts")
	}
}

// Run the production upgrade on an independent SQLite copy, with proof for
// one service notification and deliberately ambiguous/undelivered rows.
func TestInboxMigrationRequiresConfirmedRecipientAndDoesNotCreateBadges(t *testing.T) {
	h := newHarness(t)
	a, b := h.signIn("migrate-a@example.com"), h.signIn("migrate-b@example.com")
	h.mustRegister(installation(installID(8106), "ios", fcmToken(8106)), a.access)
	h.mustRegister(installation(installID(8107), "android", fcmToken(8107)), a.access)
	confirmed := h.notifyUser(a.userID, "migrate-confirmed")
	h.tick()
	for _, key := range []string{"wrong", "unsent", "email-only", "skipped"} {
		n := h.notifyUser(a.userID, key)
		switch key {
		case "wrong":
			h.exec("UPDATE notification_deliveries SET status='provider_accepted',sent_at=1,user_id=? WHERE notification_id=?", b.userID, n.NotificationID)
		case "email-only":
			h.exec("UPDATE notification_deliveries SET status='provider_accepted',sent_at=1,channel='email' WHERE id=(SELECT id FROM notification_deliveries WHERE notification_id=? LIMIT 1)", n.NotificationID)
		case "skipped":
			h.exec("UPDATE notification_deliveries SET status='skipped' WHERE notification_id=?", n.NotificationID)
		}
	}
	h.optInMarketing(a.access)
	// Simulate an accepted campaign from an older worker: those public IDs
	// used to be shared by everyone in the language cohort.
	headers := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	res := h.do(http.MethodPost, "/api/v1/admin/notifications/campaigns", campaignBody(map[string]any{"send": true}), withKey(headers, "inbox-migration-0001"))
	mustStatus(t, res, 201, "")
	h.exec("UPDATE notification_deliveries SET status='provider_accepted',sent_at=1 WHERE campaign_id=?", res.str("id"))
	copyPath := filepath.Join(t.TempDir(), "before-0048.sqlite")
	h.exec("VACUUM INTO ?", copyPath)
	db, err := database.Open(database.Options{Path: copyPath, MustExist: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Writer().Exec(`DROP TABLE notification_inbox;
		ALTER TABLE notification_campaigns DROP COLUMN inbox_reads;
		DELETE FROM schema_migrations WHERE name='0048_notification_inbox.sql'`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, want := range []int{1, 0} {
		applied, err := database.Migrate(ctx, db, migrations.FS)
		if err != nil || len(applied) != want {
			t.Fatalf("migration %v, %v", applied, err)
		}
	}
	var total, read, violations int
	var id, userID string
	err = db.Reader().QueryRow("SELECT COUNT(*),COUNT(read_at),id,user_id FROM notification_inbox").Scan(&total, &read, &id, &userID)
	if err != nil || total != 1 || read != 1 || id != confirmed.NotificationID || userID != a.userID {
		t.Fatalf("migration: total %d read %d id %q owner %q error %v", total, read, id, userID, err)
	}
	if err := db.Reader().QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&violations); err != nil || violations != 0 {
		t.Fatalf("foreign keys: %d %v", violations, err)
	}
}

func TestInboxQuietHoursExpiredSkippedAndReassignedInstallations(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.pushClock.T = time.Date(2026, 3, 11, 18, 0, 0, 0, time.UTC) // 23:00 in Kazakhstan
	a, b := h.signIn("quiet-a@example.com"), h.signIn("quiet-b@example.com")
	device := installation(installID(8108), "ios", fcmToken(8108))
	h.mustRegister(device, a.access)
	h.notifyUser(a.userID, "user-switch")
	n := accountNotice(b.userID, "email-only")
	n.Email = true
	if _, err := h.notify.NotifyUser(ctx, n); err != nil {
		t.Fatal(err)
	}
	h.mustRegister(device, b.access)
	h.tick()
	if len(h.mail.messages()) != 1 || len(h.push.messages()) > 0 || len(h.inbox(a, "").Items) != 0 || len(h.inbox(b, "").Items) != 0 {
		t.Fatal("reassigned phone or email-only message appeared")
	}
	n = accountNotice(b.userID, "deferred")
	n.Defer = true
	r, err := h.notify.NotifyUser(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	h.pushClock.Advance(10*time.Hour - time.Second)
	h.tick()
	if len(h.inbox(b, "").Items) != 0 {
		t.Fatal("published early during quiet hours")
	}
	h.pushClock.Advance(time.Second)
	h.tick()
	if p := h.inbox(b, ""); len(p.Items) != 1 || p.Items[0].ID != r.NotificationID || !p.Items[0].CreatedAt.Equal(h.pushClock.Now()) {
		t.Fatalf("incorrect publication time: %+v", p)
	}
	h.notifyUser(b.userID, "denied")
	device["notification_permission"] = "denied"
	h.mustRegister(device, b.access)
	h.tick()
	device["notification_permission"] = "authorized"
	h.mustRegister(device, b.access)
	h.notifyUser(b.userID, "expired")
	h.pushClock.Advance(25 * time.Hour)
	h.tick()
	if len(h.inbox(b, "").Items) != 1 || len(h.push.messages()) != 1 {
		t.Fatal("expired or permission-denied message was visible")
	}
}

func TestInboxDailyOccurrencesConsentAndCancellation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	user := h.signIn("daily-inbox@example.com")
	h.mustRegister(installation(installID(8109), "ios", fcmToken(8109)), user.access)
	h.optInMarketing(user.access)
	at := h.pushClock.Now().Add(time.Minute)
	daily := h.scheduleDraft("mkt:daily-inbox", domain.CategoryMarketing)
	abort := h.scheduleDraft("mkt:cancel-inbox", domain.CategoryMarketing)
	for _, c := range []domain.Campaign{daily, abort} {
		if _, ok, err := h.notify.ScheduleCampaign(ctx, c.ID, at, "2026-03-11", c.CreatedBy); !ok || err != nil {
			t.Fatalf("schedule: %v %v", ok, err)
		}
	}
	if _, ok, err := h.notify.CancelCampaign(ctx, abort.ID); !ok || err != nil {
		t.Fatalf("cancel: %v %v", ok, err)
	}
	h.tick()
	if len(h.inbox(user, "").Items) != 0 {
		t.Fatal("future messages were visible")
	}
	h.pushClock.T = at
	h.tick()
	h.tick()
	h.pushClock.Advance(24 * time.Hour)
	h.tick()
	h.tick()
	p := h.inbox(user, "")
	sent := h.push.messages()
	if len(sent) != 2 || len(p.Items) != 2 || p.Items[0].ID == p.Items[1].ID || p.Items[1].ID != sent[0].msg.Data["nid"] ||
		p.Items[0].ID != sent[1].msg.Data["nid"] || sent[0].msg.CollapseID == sent[1].msg.CollapseID ||
		*p.Items[0].Link != "aireply://home" || *p.Items[1].Link != *p.Items[0].Link {
		t.Fatalf("daily snapshots: %+v %+v", p, sent)
	}
	if _, err := h.notify.SetPreferences(ctx, user.userID, map[string]bool{"marketing": false}); err != nil {
		t.Fatal(err)
	}
	if p := h.inbox(user, ""); p.UnreadCount != 0 || len(p.Items) != 0 {
		t.Fatal("marketing opt-out retained visible promotions")
	}
	mustStatus(t, h.do(http.MethodGet, inboxPath+"/"+p.Items[0].ID, nil, h.auth(user.access)), 404, "NOT_FOUND")
}

func TestInboxGiveawayVisibilityTracksPublicationAndBothConsents(t *testing.T) {
	h := newHarness(t, withEnv("PUBLIC_BASE_URL", "https://ai-reply.kz"))
	operator := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	user := h.signIn("giveaway-inbox@example.com")
	h.mustRegister(installation(installID(8110), "ios", fcmToken(8110)), user.access)
	h.optInMarketing(user.access)
	h.setGiveawayPublication(operator, true)
	h.setGiveawayPushConsent(user.userID, true)
	body := marketingMessage(nil)
	body["link"] = "https://ai-reply.kz/giveaway?lang=ru"
	queue := func(key string) {
		draft := h.do(http.MethodPost, marketingCampaigns, body, withKey(operator, key))
		mustStatus(t, draft, 200, "")
		res := h.do(http.MethodPost, marketingCampaigns+"/"+draft.str("id")+"/send", map[string]bool{"confirm": true}, operator)
		mustStatus(t, res, 200, "")
	}
	queue("inbox-giveaway-revoke")
	h.setGiveawayPushConsent(user.userID, false)
	h.tick()
	h.setGiveawayPushConsent(user.userID, true)
	if len(h.inbox(user, "").Items) != 0 {
		t.Fatal("previously skipped promotion appeared")
	}
	queue("inbox-giveaway-send")
	h.tick()
	page := h.inbox(user, "")
	if len(page.Items) != 1 || page.Items[0].Link == nil || *page.Items[0].Link != body["link"] {
		t.Fatalf("promotion: %+v", page)
	}
	id := page.Items[0].ID
	assertHidden := func() {
		t.Helper()
		if p := h.inbox(user, ""); len(p.Items) != 0 || p.UnreadCount != 0 {
			t.Fatalf("hidden giveaway: %+v", p)
		}
		mustStatus(t, h.do(http.MethodGet, inboxPath+"/"+id, nil, h.auth(user.access)), 404, "NOT_FOUND")
		mustStatus(t, h.do(http.MethodPost, inboxPath+"/"+id+"/read", nil, h.auth(user.access)), 404, "NOT_FOUND")
		mustStatus(t, h.do(http.MethodPost, inboxPath+"/read-all", map[string]string{"through_id": id}, h.auth(user.access)), 404, "NOT_FOUND")
	}
	h.setGiveawayPublication(operator, false)
	assertHidden()
	h.setGiveawayPublication(operator, true)
	h.setGiveawayPushConsent(user.userID, false)
	assertHidden()
}

func TestInboxRejectsStaleCampaignContentAlreadyInProcessing(t *testing.T) {
	h := newHarness(t)
	s := h.signIn("stale-inbox@example.com")
	h.mustRegister(installation(installID(8111), "ios", fcmToken(8111)), s.access)
	h.optInMarketing(s.access)
	headers := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	for _, change := range []string{"data", "link", "body"} {
		res := h.do(http.MethodPost, "/api/v1/admin/notifications/campaigns", campaignBody(map[string]any{"send": true}), withKey(headers, "inbox-stale-"+change))
		mustStatus(t, res, 201, "")
		id := res.str("id")
		h.exec("UPDATE notification_campaigns SET status='processing' WHERE id=?", id)
		switch change {
		case "data":
			h.exec(`UPDATE notifications SET data='{"link":"https://ai-reply.kz/giveaway"}' WHERE campaign_id=?`, id)
		case "link":
			h.exec("UPDATE notifications SET link='https://ai-reply.kz/giveaway' WHERE campaign_id=?", id)
		case "body":
			h.exec("UPDATE notifications SET body='Розыгрыш' WHERE campaign_id=?", id)
		}
		h.tick()
		if h.text("SELECT error_code FROM notification_deliveries WHERE campaign_id=?", id) != "campaign_invalid" ||
			len(h.push.messages()) != 0 || len(h.inbox(s, "").Items) != 0 {
			t.Fatalf("stale %s reached a recipient", change)
		}
	}
}

func TestInboxReadThroughDuringProviderCall(t *testing.T) {
	h := newHarness(t)
	s := h.signIn("inbox-race@example.com")
	h.mustRegister(installation(installID(8112), "ios", fcmToken(8112)), s.access)
	top := h.notifyUser(s.userID, "previous")
	h.tick()
	fresh := h.notifyUser(s.userID, "arrived")
	sending, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	h.push.whenSending(func() { close(sending); <-release })
	go func() { defer close(done); h.tick() }()
	defer func() { close(release); <-done }()
	select {
	case <-sending:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	r := h.do(http.MethodPost, inboxPath+"/read-all", map[string]string{"through_id": top.NotificationID}, h.auth(s.access))
	page := h.inbox(s, "")
	if r.status != 200 || r.num("unread_count") != 1 || len(page.Items) != 2 || page.Items[0].ID != fresh.NotificationID ||
		page.Items[0].ReadAt != nil || page.Items[1].ReadAt == nil {
		t.Fatalf("read race: %s %+v", r.raw, page)
	}
}
