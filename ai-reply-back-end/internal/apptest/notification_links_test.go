package apptest

import (
	"net/http"
	"testing"
	"time"
)

func TestEditorInformationLinksAndLegacyDispatch(t *testing.T) {
	for _, prefix := range []string{"", "/sandbox"} {
		t.Run("environment"+prefix, func(t *testing.T) {
			base := "https://ai-reply.kz" + prefix
			h := newHarness(t, withEnv("PUBLIC_BASE_URL", base))
			admin := h.signInAdmin().headers(h.cfg.Admin.CookieName)
			h.createMarketer(admin)
			operator := h.signInMarketer(marketerPassword)
			other := "https://ai-reply.kz/sandbox/app"
			if prefix != "" {
				other = "https://ai-reply.kz/app"
			}
			for _, link := range []string{other, base + "/app?lang=kk&next=/payment", base + "/account", base + "/app#pay", "https://help.ai-reply.kz/app", "aireply://inbox?purchase=1"} {
				msg := marketingMessage(nil)
				msg["link"] = link
				mustStatus(t, h.do(http.MethodPost, marketingCampaigns, msg, withKey(operator, "unsafe-link")), 400, "INVALID_REQUEST")
				mustStatus(t, h.do(http.MethodPost, "/api/v1/admin/notifications/campaigns", campaignBody(map[string]any{"link": link}), withKey(admin, "unsafe-admin-link")), 400, "INVALID_REQUEST")
			}
			user := h.signIn("device@example.com")
			h.optInMarketing(user.access)
			h.mustRegister(installation(installID(7942), "android", fcmToken(7942)), user.access)
			msg := marketingMessage(nil)
			link := base + "/app?lang=uz"
			msg["link"], msg["button"] = link, "details"
			draft := h.do(http.MethodPost, marketingCampaigns, msg, withKey(operator, "link-draft"))
			mustStatus(t, draft, 200, "")
			path := marketingCampaigns + "/" + draft.str("id")
			at := h.pushClock.Now().Add(time.Minute)
			mustStatus(t, h.do(http.MethodPost, path+"/schedule", map[string]any{"at": at, "confirm": true, "daily_until": at.Add(24 * time.Hour).Format(time.DateOnly)}, operator), 200, "")
			h.pushClock.Advance(time.Minute)
			h.tick()
			if got := h.push.messages(); len(got) != 1 || got[0].msg.Data["link"] != link || got[0].msg.Data["button"] != "details" {
				t.Fatal("daily campaign changed link")
			}
			h.exec("UPDATE notification_campaigns SET link=? WHERE id=?", base+"/giveaway", draft.str("id"))
			h.pushClock.Advance(24 * time.Hour)
			h.tick()
			if len(h.push.messages()) != 1 {
				t.Fatal("unsafe legacy schedule reached provider")
			}
		})
	}
}

func TestAdminTestOnlyTargetsSelfAndCannotDowngradeGiveaway(t *testing.T) {
	h := newHarness(t, withEnv("PUBLIC_BASE_URL", "https://ai-reply.kz"))
	admin := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	h.createMarketer(admin)
	marketer := h.signInMarketer(marketerPassword)
	self, other := h.signIn(adminEmail), h.signIn("other@example.com")
	for i, user := range []session{self, other} {
		h.optInMarketing(user.access)
		h.mustRegister(installation(installID(7740+i), "ios", fcmToken(7740+i)), user.access)
	}
	const path = "/api/v1/admin/notifications/"
	body := campaignBody(map[string]any{"link": "aireply://inbox", "button": "open", "audience": map[string]any{"emails": []string{"other@example.com"}}})
	mustStatus(t, h.do(http.MethodPost, path+"test", body, withKey(marketer, "not-allowed")), 403, "FORBIDDEN")
	for i, code := range []int{201, 200} {
		got := h.do(http.MethodPost, path+"test", body, withKey(admin, "own-test-retry"))
		mustStatus(t, got, code, "")
		if got.num("device_count") != 1 || got.str("link") != "aireply://inbox" || got.str("data", "button") != "open" {
			t.Fatalf("test %d: bad preview", i)
		}
		h.tick()
	}
	if got := sentTokens(h.push); len(got) != 1 || got[fcmToken(7740)] != 1 {
		t.Fatal("test escaped its owner or retried")
	}
	for _, c := range []map[string]any{
		{"category": "subscription", "link": "aireply://purchase"},
		{"category": "system", "link": "https://ai-reply.kz/giveaway"},
		{"data": map[string]string{"conversation_id": "override"}},
	} {
		mustStatus(t, h.do(http.MethodPost, path+"campaigns", campaignBody(c), withKey(admin, "invalid-override")), 400, "INVALID_REQUEST")
	}
	h.setGiveawayPublication(admin, true)
	h.setGiveawayPushConsent(self.userID, true)
	for i, tc := range []struct {
		fields   map[string]any
		giveaway bool
	}{
		{map[string]any{"link": "https://ai-reply.kz/giveaway?lang=kk"}, true},
		{map[string]any{"image": true}, true},
		{map[string]any{"title": map[string]string{"ru": "Новости", "kk": "Ұтыс ойыны", "en": "News"}}, false},
		{map[string]any{"body": map[string]string{"kk": "A", "ru": "РоЗы-грыш", "en": "B"}}, false},
	} {
		c := tc.fields
		c["send"] = true
		c["audience"] = map[string]any{"giveaway": false}
		res := h.do(http.MethodPost, path+"campaigns", campaignBody(c), withKey(admin, "promotion-"+string(rune('a'+i))))
		mustStatus(t, res, 201, "")
		wantDevices := 2
		if tc.giveaway {
			wantDevices = 1
		}
		giveaway := res.body["audience"].(map[string]any)["giveaway"] == true
		if res.num("device_count") != float64(wantDevices) || giveaway != tc.giveaway {
			t.Fatalf("unexpected audience for case %d: %s", i, res.raw)
		}
		h.tick()
	}
	if got := sentTokens(h.push); len(got) != 2 || got[fcmToken(7740)] != 5 || got[fcmToken(7741)] != 2 {
		t.Fatal("incorrect promotion receipts")
	}
}

func TestCampaignButtonsRequireMatchingLinksAndPreserveOptIn(t *testing.T) {
	h := newHarness(t, withEnv("PUBLIC_BASE_URL", "https://ai-reply.kz"))
	admin := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	h.createMarketer(admin)
	operator := h.signInMarketer(marketerPassword)
	const path = "/api/v1/admin/notifications/campaigns"
	for _, tc := range []struct{ button, link string }{
		{"details", ""}, {"open", ""}, {"pro", "aireply://subscription"},
		{"subscribe", "https://ai-reply.kz/app"}, {"rules", "https://ai-reply.kz/offer"},
		{"rules", "https://ai-reply.kz/sandbox/giveaway"}, {"transfer", "aireply://purchase"},
	} {
		msg := marketingMessage(nil)
		msg["button"], msg["link"] = tc.button, tc.link
		mustStatus(t, h.do(http.MethodPost, marketingCampaigns, msg, withKey(operator, "invalid-action")), 400, "INVALID_REQUEST")
		body := campaignBody(map[string]any{"link": tc.link, "button": tc.button})
		mustStatus(t, h.do(http.MethodPost, path, body, withKey(admin, "invalid-admin-action")), 400, "INVALID_REQUEST")
	}
	custom := campaignBody(map[string]any{"link": "aireply://purchase", "data": map[string]string{"button": "subscribe"}})
	mustStatus(t, h.do(http.MethodPost, path, custom, withKey(admin, "reserved-button")), 400, "INVALID_REQUEST")
	for i, tc := range []struct{ button, link, label string }{
		{"rules", "https://ai-reply.kz/giveaway?lang=ru", "Наши условия"},
		{"subscribe", "aireply://purchase", "Дарим 1 000 000 ₸ пользователям Reply AI Pro"},
		{"pro", "aireply://purchase", "Каждую неделю определяем обладателя денежного подарка"},
	} {
		key := withKey(admin, "draft-action-"+string(rune('a'+i)))
		body := campaignBody(map[string]any{"link": tc.link, "button": tc.button, "title": map[string]string{"ru": tc.label, "kk": "Жаңалық", "en": "News"}})
		res := h.do(http.MethodPost, path, body, key)
		mustStatus(t, res, 201, "")
		giveaway := res.body["audience"].(map[string]any)["giveaway"] == true
		if res.str("data", "button") != tc.button || giveaway != (tc.button == "rules") {
			t.Fatalf("unexpected button or audience for %s: %s", tc.button, res.raw)
		}
		body["button"] = "open"
		mustStatus(t, h.do(http.MethodPost, path, body, key), 409, "CONFLICT")
	}
	h.tick()
	if len(h.push.messages()) != 0 {
		t.Fatal("draft sent to provider")
	}
}
