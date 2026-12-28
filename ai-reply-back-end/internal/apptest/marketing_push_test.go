package apptest

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

const (
	marketingAPI       = "/api/v1/admin/marketing"
	marketingCampaigns = marketingAPI + "/campaigns"
)

func marketingMessage(audience map[string]any) map[string]any {
	return map[string]any{
		"name": "Обновление", "link": "aireply://subscription", "audience": audience,
		"title":    map[string]string{"ru": "Новости", "kk": "Жаңалықтар"},
		"body":     map[string]string{"ru": "Посмотри, что нового", "kk": "Жаңалықтарды қараңыз"},
		"fallback": "ru",
	}
}

func (h *harness) setGiveawayPublication(operator map[string]string, published bool) {
	h.t.Helper()
	page := h.do(http.MethodGet, marketingAPI+"/page", nil, operator)
	mustStatus(h.t, page, http.StatusOK, "")
	page.body["published"] = published
	mustStatus(h.t, h.do(http.MethodPost, marketingAPI+"/page", page.body, operator), http.StatusOK, "")
}

func (h *harness) setGiveawayPushConsent(userID string, enabled bool) {
	h.t.Helper()
	h.exec(`INSERT INTO giveaway_push_consents(user_id,opted_in,updated_at) VALUES(?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET opted_in=excluded.opted_in,updated_at=excluded.updated_at`,
		userID, enabled, h.pushClock.Now().UnixMilli())
}

func TestMarketingPreviewDraftAndOptedInSend(t *testing.T) {
	h := newHarness(t, approvedEntitlements(), withEnv("PUBLIC_BASE_URL", "https://ai-reply.kz"))
	h.pushClock.T = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	h.clock.T = h.pushClock.T
	admin := h.signInAdmin()
	h.createMarketer(admin.headers(h.cfg.Admin.CookieName))
	operator := h.signInMarketer(marketerPassword)

	// One eligible Pro subscriber, one other opted-in account and a Pro
	// account that never consented. No provider calls go outside this harness.
	pro := h.signIn("eligible@example.com")
	other := h.signIn("basic@example.com")
	silent := h.signIn("silent@example.com")
	h.assignPlan(admin, pro.userID, "pro_monthly", "")
	h.assignPlan(admin, silent.userID, "pro_yearly", "")
	h.mustRegister(installation(installID(601), "android", fcmToken(601)), pro.access)
	h.mustRegister(installation(installID(602), "ios", fcmToken(602)), other.access)
	h.mustRegister(installation(installID(603), "android", fcmToken(603)), silent.access)
	h.optInMarketing(pro.access)
	h.optInMarketing(other.access)
	h.setGiveawayPublication(operator, true)
	h.setGiveawayPushConsent(pro.userID, true)

	filter := map[string]any{"pro": "with", "languages": []string{"kk"}, "platforms": []string{"android"}, "giveaway": true}
	preview := h.do(http.MethodPost, marketingAPI+"/preview", filter, operator)
	mustStatus(t, preview, http.StatusOK, "")
	if preview.num("users") != 1 || preview.num("android") != 1 || preview.num("ios") != 0 || preview.num("by_language", "kk", "devices") != 1 {
		t.Fatalf("unexpected Pro reach: %s", preview.raw)
	}
	without := h.do(http.MethodPost, marketingAPI+"/preview", map[string]string{"pro": "without"}, operator)
	mustStatus(t, without, http.StatusOK, "")
	if without.num("users") != 1 || without.num("ios") != 1 || without.num("android") != 0 {
		t.Fatalf("unexpected non-Pro reach: %s", without.raw)
	}
	// The fixed giveaway artwork must enforce the same consent as the preview,
	// even if the editor omits the audience flag.
	delete(filter, "giveaway")
	body := marketingMessage(filter)
	body["image"] = true
	headers := withKey(operator, "draft-12345678")
	draft := h.do(http.MethodPost, marketingCampaigns, body, headers)
	mustStatus(t, draft, http.StatusOK, "")
	id := draft.str("id")
	again := h.do(http.MethodPost, marketingCampaigns, body, headers)
	if id == "" || draft.str("status") != "draft" || again.str("id") != id {
		t.Fatalf("draft or retry: %s / %s", draft.raw, again.raw)
	}
	body["name"] = "Другая рассылка"
	mustStatus(t, h.do(http.MethodPost, marketingCampaigns, body, headers), http.StatusConflict, "CONFLICT")
	send := marketingCampaigns + "/" + id + "/send"
	mustStatus(t, h.do(http.MethodPost, send, map[string]bool{"confirm": false}, operator), http.StatusBadRequest, "INVALID_REQUEST")
	h.tick()
	if len(h.pushesOf(domain.TypeCampaign)) != 0 || h.scalar(`SELECT COUNT(*) FROM notification_deliveries WHERE campaign_id=?`, id) != 0 {
		t.Fatal("preview or unconfirmed draft queued messages")
	}
	for i := 0; i < 2; i++ {
		res := h.do(http.MethodPost, send, map[string]bool{"confirm": true}, operator)
		mustStatus(t, res, http.StatusOK, "")
		audience, _ := res.body["audience"].(map[string]any)
		if res.str("status") != "queued" || res.num("recipients") != 1 || res.str("text", "ru", "title") != "Новости" ||
			audience["giveaway"] != true {
			t.Fatalf("send: %s", res.raw)
		}
	}
	h.tick()
	h.tick()
	count := 0
	for _, sent := range h.push.messages() {
		if sent.msg.Data["type"] != domain.TypeCampaign {
			continue
		}
		count++
		if sent.token != fcmToken(601) || sent.msg.Title != "Жаңалықтар" || sent.msg.Category != domain.CategoryMarketing || sent.msg.Data["link"] != "aireply://subscription" || sent.msg.Data["marketing_image"] != "https://ai-reply.kz/static/giveaway.jpg" {
			t.Fatalf("unexpected marketing delivery: %+v", sent)
		}
	}
	if count != 1 || h.scalar(`SELECT COUNT(*) FROM admin_audit_logs WHERE action='campaign.send' AND entity_id=?`, id) != 1 {
		t.Fatalf("wanted exactly one push and one send audit entry, got %d pushes", count)
	}
	list := h.do(http.MethodGet, marketingCampaigns+"?status=completed", nil, operator)
	mustStatus(t, list, http.StatusOK, "")
	if list.num("total") != 1 || !strings.Contains(string(list.raw), `"provider_accepted":1`) {
		t.Fatalf("report: %s", list.raw)
	}
	for _, secret := range []string{"records", "user_id", "created_by", "idempotency_key", "@", "device_id", pro.userID, installID(601), fcmToken(601)} {
		if strings.Contains(string(preview.raw), secret) || strings.Contains(string(list.raw), secret) {
			t.Fatalf("marketing exposed %q", secret)
		}
	}
}

func TestMarketingPlainTextKeepsPreviewAudienceWithoutPublishedGiveaway(t *testing.T) {
	h := newHarness(t)
	h.createMarketer(h.signInAdmin().headers(h.cfg.Admin.CookieName))
	operator := h.signInMarketer(marketerPassword)
	optedIn, silent := h.signIn("offers@example.com"), h.signIn("silent@example.com")
	h.optInMarketing(optedIn.access)
	h.mustRegister(installation(installID(710), "ios", fcmToken(710)), optedIn.access)
	h.mustRegister(installation(installID(711), "android", fcmToken(711)), silent.access)

	filter := map[string]any{"giveaway": false}
	preview := h.do(http.MethodPost, marketingAPI+"/preview", filter, operator)
	mustStatus(t, preview, http.StatusOK, "")
	if preview.num("users") != 1 || preview.num("devices") != 1 {
		t.Fatalf("unexpected preview: %s", preview.raw)
	}
	const title = "Дарим 1 000 000 ₸ 🎁"
	const text = "Оформи подписку Pro и получи шанс выиграть 100 000 ₸. Первые итоги 3 января."
	body := map[string]any{
		"name": title, "title": map[string]string{"ru": title}, "body": map[string]string{"ru": text},
		"fallback": "ru", "audience": filter, "link": "",
	}
	draft := h.do(http.MethodPost, marketingCampaigns, body, withKey(operator, "marketing-text-only"))
	mustStatus(t, draft, http.StatusOK, "")
	send := marketingCampaigns + "/" + draft.str("id") + "/send"
	res := h.do(http.MethodPost, send, map[string]bool{"confirm": true}, operator)
	mustStatus(t, res, http.StatusOK, "")
	if res.num("recipients") != preview.num("users") || res.body["audience"].(map[string]any)["giveaway"] != false {
		t.Fatalf("text changed the selected audience: %s", res.raw)
	}
	h.tick()
	if got := h.push.messages(); len(got) != 1 || got[0].token != fcmToken(710) || got[0].msg.Title != title || got[0].msg.Body != text {
		t.Fatal("plain text should reach only the opted-in account, unchanged")
	}
}

func TestMarketingGiveawayRequiresBothConsentsAtPreviewAndDispatch(t *testing.T) {
	h := newHarness(t)
	h.pushClock.T = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	h.clock.T = h.pushClock.T
	h.createMarketer(h.signInAdmin().headers(h.cfg.Admin.CookieName))
	operator := h.signInMarketer(marketerPassword)
	recipient := func(email string, seed int, marketing bool) string {
		t.Helper()
		u := h.signIn(email)
		h.mustRegister(installation(installID(seed), "android", fcmToken(seed)), u.access)
		if marketing {
			h.optInMarketing(u.access)
		}
		return u.userID
	}
	// Accepting the giveaway rules does not subscribe the account to giveaway pushes.
	joined := recipient("only-marketing@example.com", 607, true)
	h.exec(`INSERT INTO giveaway_consents(user_id,accepted_at,version) VALUES(?,?,'2026-12-25')`, joined, h.clock.Now().UnixMilli())
	h.setGiveawayPushConsent(recipient("only-giveaway@example.com", 608, false), true)
	h.setGiveawayPushConsent(recipient("both-opt-ins@example.com", 609, true), true)
	revoking := recipient("revoking@example.com", 610, true)
	h.setGiveawayPushConsent(revoking, true)
	h.setGiveawayPushConsent(recipient("opted-out@example.com", 611, true), false)

	preview := func(giveaway bool, want int) {
		t.Helper()
		res := h.do(http.MethodPost, marketingAPI+"/preview", map[string]bool{"giveaway": giveaway}, operator)
		mustStatus(t, res, http.StatusOK, "")
		if res.num("users") != float64(want) || res.num("devices") != float64(want) {
			t.Fatalf("giveaway=%v: expected %d opted-in devices, got %s", giveaway, want, res.raw)
		}
	}
	queue := func(key string, image bool, want int) string {
		t.Helper()
		// A text-only giveaway and an image with an explicit false flag both
		// need the additional consent. A normal marketing draft does not.
		body := marketingMessage(map[string]any{"giveaway": !image})
		body["image"] = image
		draft := h.do(http.MethodPost, marketingCampaigns, body, withKey(operator, key))
		mustStatus(t, draft, http.StatusOK, "")
		id := draft.str("id")
		res := h.do(http.MethodPost, marketingCampaigns+"/"+id+"/send", map[string]bool{"confirm": true}, operator)
		mustStatus(t, res, http.StatusOK, "")
		if res.num("recipients") != float64(want) || h.scalar(`SELECT count(*) FROM notification_deliveries WHERE campaign_id=? AND status='queued'`, id) != want {
			t.Fatalf("expected %d queued giveaway recipients: %s", want, res.raw)
		}
		return id
	}
	preview(false, 4)
	preview(true, 0)
	h.setGiveawayPublication(operator, true)
	preview(true, 2)
	id := queue("giveaway-text", false, 2)
	h.setGiveawayPushConsent(revoking, false)
	preview(true, 1)
	h.tick()
	if len(h.push.messages()) != 1 || sentTokens(h.push)[fcmToken(609)] != 1 ||
		h.scalar(`SELECT count(*) FROM notification_deliveries WHERE campaign_id=? AND status='skipped'`, id) != 1 {
		t.Fatal("dispatch must exclude a recipient who withdrew giveaway consent after queueing")
	}
	id = queue("giveaway-artwork", true, 1)
	h.setGiveawayPublication(operator, false)
	preview(true, 0)
	preview(false, 4)
	h.tick()
	if len(h.push.messages()) != 1 || h.scalar(`SELECT count(*) FROM notification_deliveries WHERE campaign_id=? AND status='skipped'`, id) != 1 {
		t.Fatal("unpublishing the page must stop outstanding giveaway pushes")
	}
}

func TestMarketingRejectsPrivilegedInputsAndGeneralCampaigns(t *testing.T) {
	h := newHarness(t)
	full := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	h.createMarketer(full)
	operator := h.signInMarketer(marketerPassword)
	mustStatus(t, h.do(http.MethodGet, marketingCampaigns, nil, nil), http.StatusUnauthorized, "UNAUTHORIZED")
	mustStatus(t, h.do(http.MethodPost, marketingCampaigns, marketingMessage(nil), map[string]string{"Cookie": operator["Cookie"]}), http.StatusForbidden, "CSRF_MISMATCH")
	mustStatus(t, h.do(http.MethodPost, marketingCampaigns, marketingMessage(nil), operator), http.StatusBadRequest, "INVALID_REQUEST")
	for key, value := range map[string]any{
		"category": "system", "data": map[string]string{"override": "ignored"}, "send": true, "notification_type": "security",
		"audience": map[string]any{"emails": []string{"arbitrary@example.com"}}, "link": "https://ai-reply.kz/payment",
	} {
		body := marketingMessage(nil)
		body[key] = value
		res := h.do(http.MethodPost, marketingCampaigns, body, withKey(operator, "invalid-marketing"))
		mustStatus(t, res, http.StatusBadRequest, "INVALID_REQUEST")
	}
	for _, filter := range []map[string]any{{"user_ids": []string{"test-user"}}, {"emails": []string{"somebody@example.com"}}, {"pro": "invalid"}} {
		mustStatus(t, h.do(http.MethodPost, marketingAPI+"/preview", filter, operator), http.StatusBadRequest, "INVALID_REQUEST")
	}
	general := "/api/v1/admin/notifications/campaigns"
	mustStatus(t, h.do(http.MethodPost, general, campaignBody(nil), withKey(full, "mkt:reserved-key")), http.StatusBadRequest, "INVALID_REQUEST")
	banner := campaignBody(map[string]any{"data": map[string]string{"marketing_image": "https://ai-reply.kz/static/giveaway.jpg"}})
	mustStatus(t, h.do(http.MethodPost, general, banner, withKey(full, "reserved-banner")), http.StatusBadRequest, "INVALID_REQUEST")
	for _, category := range []string{"system", "marketing"} {
		old := h.do(http.MethodPost, general, campaignBody(map[string]any{"category": category}), withKey(full, "general-"+category))
		if category == "system" {
			mustStatus(t, old, http.StatusBadRequest, "INVALID_REQUEST")
			continue
		}
		mustStatus(t, old, http.StatusCreated, "")
		for _, action := range []string{"send", "cancel", "schedule"} {
			res := h.do(http.MethodPost, marketingCampaigns+"/"+old.str("id")+"/"+action, map[string]bool{"confirm": true}, operator)
			mustStatus(t, res, http.StatusNotFound, "NOT_FOUND")
		}
	}
	list := h.do(http.MethodGet, marketingCampaigns, nil, operator)
	mustStatus(t, list, http.StatusOK, "")
	if list.num("total") != 0 || h.scalar(`SELECT COUNT(*) FROM notification_campaigns WHERE status='draft'`) != 1 {
		t.Fatalf("general admin campaigns leaked or were modified: %s", list.raw)
	}
}

func TestMarketingTestMessageOnlyReachesOwnOptedInAccount(t *testing.T) {
	h := newHarness(t)
	h.createMarketer(h.signInAdmin().headers(h.cfg.Admin.CookieName))
	operator := h.signInMarketer(marketerPassword)
	other := h.signIn("not-the-operator@example.com")
	h.optInMarketing(other.access)
	h.mustRegister(installation(installID(604), "android", fcmToken(604)), other.access)
	test := func(key string) response {
		// Even a broad audience from the editor cannot turn a test into a broadcast.
		body := marketingMessage(map[string]any{"giveaway": true})
		body["image"] = true
		res := h.do(http.MethodPost, marketingAPI+"/test", body, withKey(operator, key))
		mustStatus(t, res, http.StatusOK, "")
		h.tick()
		return res
	}
	test("absent-account")
	self := h.signIn(marketerEmail)
	h.mustRegister(installation(installID(605), "ios", fcmToken(605)), self.access)
	test("no-opt-in")
	if len(h.push.messages()) != 0 {
		t.Fatal("test sent without a matching opted-in app account")
	}
	h.optInMarketing(self.access)
	test("missing-giveaway-consent")
	h.setGiveawayPushConsent(self.userID, true)
	test("missing-publication")
	if len(h.push.messages()) != 0 {
		t.Fatal("test bypassed giveaway permission or publication")
	}
	h.setGiveawayPublication(operator, true)
	sent := test("self-test")
	test("self-test")
	if sent.num("devices") != 1 || len(h.push.messages()) != 1 || sentTokens(h.push)[fcmToken(605)] != 1 {
		t.Fatal("test must reach the operator exactly once")
	}
	mustStatus(t, h.do(http.MethodPost, marketingCampaigns+"/"+sent.str("id")+"/send", map[string]bool{"confirm": true}, operator), http.StatusNotFound, "NOT_FOUND")
	if list := h.do(http.MethodGet, marketingCampaigns, nil, operator); list.num("total") != 0 {
		t.Fatalf("test push exposed in broadcasts: %s", list.raw)
	}
}

func TestMarketingScheduleRequiresConfirmationAndCanBeCancelled(t *testing.T) {
	h := newHarness(t)
	full := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	id := h.createMarketer(full)
	operator := h.signInMarketer(marketerPassword)
	target := h.signIn("scheduled-marketing@example.com")
	h.mustRegister(installation(installID(606), "android", fcmToken(606)), target.access)
	draft := h.do(http.MethodPost, marketingCampaigns, marketingMessage(nil), withKey(full, "scheduled-draft"))
	mustStatus(t, draft, http.StatusOK, "")
	path := marketingCampaigns + "/" + draft.str("id")
	at := h.pushClock.Now().Add(time.Minute)
	until := at.In(domain.MarketingLocation).AddDate(0, 0, 2).Format(time.DateOnly)
	body := map[string]any{"at": at, "daily_until": until}
	mustStatus(t, h.do(http.MethodPost, path+"/schedule", body, operator), http.StatusBadRequest, "INVALID_REQUEST")
	body["confirm"] = true
	for i := 0; i < 2; i++ {
		res := h.do(http.MethodPost, path+"/schedule", body, operator)
		mustStatus(t, res, http.StatusOK, "")
		if res.str("status") != "scheduled" || res.str("schedule", "daily_until") != until {
			t.Fatalf("schedule: %s", res.raw)
		}
	}
	if h.text(`SELECT schedule_set_by FROM notification_campaigns WHERE id=?`, draft.str("id")) != id {
		t.Fatal("publisher must be the operator who scheduled the draft")
	}
	mustStatus(t, h.do(http.MethodPost, path+"/send", map[string]bool{"confirm": true}, operator), http.StatusConflict, "CONFLICT")
	h.optInMarketing(target.access)
	h.tick()
	if len(h.push.messages()) != 0 {
		t.Fatal("scheduled push sent early")
	}
	h.pushClock.Advance(time.Minute)
	h.tick()
	if len(h.push.messages()) != 1 {
		t.Fatal("scheduled push missed a subscriber who opted in before dispatch")
	}
	mustStatus(t, h.do(http.MethodPost, path+"/cancel", map[string]bool{"confirm": true}, operator), http.StatusOK, "")
	h.pushClock.Advance(24 * time.Hour)
	h.tick()
	if len(h.push.messages()) != 1 {
		t.Fatal("cancelled daily schedule sent again")
	}
}
