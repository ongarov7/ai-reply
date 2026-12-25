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
			msg["link"] = link
			draft := h.do(http.MethodPost, marketingCampaigns, msg, withKey(operator, "link-draft"))
			mustStatus(t, draft, 200, "")
			path := marketingCampaigns + "/" + draft.str("id")
			at := h.pushClock.Now().Add(time.Minute)
			mustStatus(t, h.do(http.MethodPost, path+"/schedule", map[string]any{"at": at, "confirm": true, "daily_until": at.Add(24 * time.Hour).Format(time.DateOnly)}, operator), 200, "")
			h.pushClock.Advance(time.Minute)
			h.tick()
			if got := h.push.messages(); len(got) != 1 || got[0].msg.Data["link"] != link {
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
	body := campaignBody(map[string]any{"link": "aireply://inbox", "audience": map[string]any{"emails": []string{"other@example.com"}}})
	mustStatus(t, h.do(http.MethodPost, path+"test", body, withKey(marketer, "not-allowed")), 403, "FORBIDDEN")
	for i, code := range []int{201, 200} {
		got := h.do(http.MethodPost, path+"test", body, withKey(admin, "own-test-retry"))
		mustStatus(t, got, code, "")
		if got.num("device_count") != 1 || got.str("link") != "aireply://inbox" {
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
	for i, c := range []map[string]any{
		{"link": "https://ai-reply.kz/giveaway?lang=kk"},
		{"image": true},
		{"title": map[string]string{"ru": "Новости", "kk": "Ұтыс ойыны", "en": "News"}},
		{"body": map[string]string{"kk": "A", "ru": "РоЗы-грыш", "en": "B"}},
	} {
		c["send"] = true
		c["audience"] = map[string]any{"giveaway": false}
		res := h.do(http.MethodPost, path+"campaigns", campaignBody(c), withKey(admin, "promotion-"+string(rune('a'+i))))
		mustStatus(t, res, 201, "")
		if res.num("device_count") != 1 || res.body["audience"].(map[string]any)["giveaway"] != true {
			t.Fatal("legacy audience shortcut")
		}
		h.tick()
	}
	if got := sentTokens(h.push); len(got) != 1 || got[fcmToken(7740)] != 5 {
		t.Fatal("incorrect promotion receipts")
	}
}
