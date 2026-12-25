package apptest

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/push"
	"github.com/aireply/ai-reply-back-end/migrations"
)

func TestInboxButtonFollowsFrozenLinkAndSurvivesRetry(t *testing.T) {
	h := newHarness(t)
	user := h.signIn("inbox-button@example.com")
	h.mustRegister(installation(installID(8113), "ios", fcmToken(8113)), user.access)
	h.optInMarketing(user.access)
	operator := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	body := marketingMessage(nil)
	body["button"], body["link"] = "subscribe", "aireply://purchase"
	draft := h.do(http.MethodPost, marketingCampaigns, body, withKey(operator, "inbox-subscribe"))
	mustStatus(t, draft, 200, "")
	id := draft.str("id")
	send := h.do(http.MethodPost, marketingCampaigns+"/"+id+"/send", map[string]bool{"confirm": true}, operator)
	mustStatus(t, send, 200, "")
	h.push.respond(push.Result{Outcome: push.Retry, Code: "UNAVAILABLE"})
	h.tick()
	// Simulate a changed template during backoff. Already published messages
	// must keep their original action on the next provider attempt.
	h.exec(`UPDATE notification_campaigns SET data='{"button":"pro"}' WHERE id=?`, id)
	h.exec(`UPDATE notifications SET data='{"button":"pro"}' WHERE campaign_id=?`, id)
	h.pushClock.Advance(time.Minute)
	h.tick()
	messages := h.push.messages()
	page := h.inbox(user, "")
	if len(messages) != 2 || len(page.Items) != 1 || page.Items[0].Button != "subscribe" || page.Items[0].Link == nil || *page.Items[0].Link != "aireply://purchase" {
		t.Fatalf("unexpected snapshot: %+v, %d attempts", page, len(messages))
	}
	item := page.Items[0]
	for _, sent := range messages {
		if sent.msg.Data["button"] != item.Button || sent.msg.Data["link"] != *item.Link || sent.msg.Data["nid"] != item.ID {
			t.Fatalf("retry changed payload: %+v", sent.msg)
		}
	}
	path := inboxPath + "/" + item.ID
	if detail := h.do(http.MethodGet, path, nil, h.auth(user.access)); detail.str("button") != "subscribe" {
		t.Fatalf("missing action in item: %s", detail.raw)
	}
	// Stale rows cannot display actions against a removed, invalid or
	// incompatible link, including a Pro action on another in-app screen.
	for _, link := range []string{"", "https://ai-reply.kz/payment", "aireply://inbox"} {
		h.exec("UPDATE notification_inbox SET link=? WHERE id=?", link, item.ID)
		detail := h.do(http.MethodGet, path, nil, h.auth(user.access))
		if _, present := detail.body["button"]; present || detail.status != 200 || h.inbox(user, "").Items[0].Button != "" {
			t.Fatalf("invalid action for %q: %s", link, detail.raw)
		}
	}
}

func TestInboxButtonMigrationLeavesOldActionsAbsent(t *testing.T) {
	h := newHarness(t)
	s := h.signIn("inbox-button-upgrade@example.com")
	h.mustRegister(installation(installID(8114), "android", fcmToken(8114)), s.access)
	n := h.notifyUser(s.userID, "before-button")
	h.tick()
	copyPath := filepath.Join(t.TempDir(), "before-0049.sqlite")
	h.exec("VACUUM INTO ?", copyPath)
	db, err := database.Open(database.Options{Path: copyPath, MustExist: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Writer().Exec(`ALTER TABLE notification_inbox DROP COLUMN button;
		DELETE FROM schema_migrations WHERE name='0049_notification_inbox_button.sql'`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		applied, err := database.Migrate(context.Background(), db, migrations.FS)
		if err != nil || len(applied) != want {
			t.Fatalf("migration: %v %v", applied, err)
		}
	}
	var link, button string
	err = db.Reader().QueryRow("SELECT link,button FROM notification_inbox WHERE id=? AND read_at IS NULL", n.NotificationID).Scan(&link, &button)
	if err != nil || link != "aireply://settings" || button != "" {
		t.Fatalf("existing link or read state changed: %q %q %v", link, button, err)
	}
}

func TestInboxButtonsMatchMarketingPushAndItem(t *testing.T) {
	h := newHarness(t, withEnv("PUBLIC_BASE_URL", "https://ai-reply.kz"))
	s := h.signIn("all-inbox-buttons@example.com")
	h.mustRegister(installation(installID(8115), "ios", fcmToken(8115)), s.access)
	h.optInMarketing(s.access)
	operator := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	h.setGiveawayPublication(operator, true)
	h.setGiveawayPushConsent(s.userID, true)
	for index, tc := range []struct{ button, link string }{
		{"open", "aireply://inbox"},
		{"pro", "aireply://purchase"},
		{"subscribe", "aireply://purchase"},
		{"details", "https://ai-reply.kz/app?lang=ru"},
		{"rules", "https://ai-reply.kz/giveaway?lang=uz"},
	} {
		body := marketingMessage(nil)
		body["button"], body["link"] = tc.button, tc.link
		draft := h.do(http.MethodPost, marketingCampaigns, body, withKey(operator, "button-test-"+tc.button))
		mustStatus(t, draft, 200, "")
		res := h.do(http.MethodPost, marketingCampaigns+"/"+draft.str("id")+"/send", map[string]bool{"confirm": true}, operator)
		mustStatus(t, res, 200, "")
		h.tick()
		messages, items := h.push.messages(), h.inbox(s, "").Items
		if len(items) != index+1 || len(messages) != index+1 {
			t.Fatalf("%s: %d items, %d sends", tc.button, len(items), len(messages))
		}
		msg, item := messages[index].msg, items[0]
		detail := h.do(http.MethodGet, inboxPath+"/"+item.ID, nil, h.auth(s.access))
		if item.Link == nil || *item.Link != tc.link || item.Button != tc.button || msg.Data["button"] != tc.button ||
			msg.Data["link"] != tc.link || msg.Data["nid"] != item.ID || detail.str("button") != tc.button || detail.str("link") != tc.link {
			t.Fatalf("action mismatch for %s: %+v %+v %s", tc.button, item, msg, detail.raw)
		}
	}
}
