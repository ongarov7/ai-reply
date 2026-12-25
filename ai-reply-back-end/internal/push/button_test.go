package push

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFCMNotificationButtons(t *testing.T) {
	for _, tc := range []struct{ button, link, category string }{
		{"open", "aireply://inbox", "REPLY_AI_OPEN"},
		{"pro", "aireply://purchase", "REPLY_AI_PRO"},
		{"subscribe", "aireply://purchase", "REPLY_AI_SUBSCRIBE"},
		{"details", "https://ai-reply.kz/app?lang=en", "REPLY_AI_DETAILS"},
		{"rules", "https://ai-reply.kz/giveaway", "REPLY_AI_RULES"},
		{"rules", "https://ai-reply.kz/sandbox/giveaway?lang=kk", "REPLY_AI_RULES"},
		{"pro", "aireply://subscription", ""},
		{"subscribe", "https://ai-reply.kz/app", ""},
		{"rules", "https://ai-reply.kz/offer", ""},
		{"rules", "https://example.com/giveaway", ""},
		{"open", "", ""},
		{"details", "", ""},
		{"unexpected", "aireply://home", ""},
		{"", "aireply://inbox", ""},
	} {
		msg := testMessage()
		msg.Category = "marketing"
		msg.Data["category"] = "marketing"
		msg.Data["button"] = tc.button
		msg.Data["link"] = tc.link
		req := buildFCMMessage("target", msg, time.Now()).Message
		if req.Notification == nil || req.Data["nid"] != "n-1" || req.Data["did"] != "d-1" ||
			req.Data["category"] != "marketing" || req.APNs.Payload.APS.ThreadID != "marketing" || req.Data["link"] != tc.link {
			t.Fatalf("message fields changed: %+v", req)
		}
		if msg.Data["button"] != tc.button {
			t.Fatal("builder mutated shared data")
		}
		raw, err := json.Marshal(req.APNs.Payload.APS)
		if err != nil {
			t.Fatal(err)
		}
		var aps map[string]string
		if err := json.Unmarshal(raw, &aps); err != nil {
			t.Fatal(err)
		}
		button, buttonPresent := req.Data["button"]
		category, categoryPresent := aps["category"]
		want := tc.category != ""
		if buttonPresent != want || categoryPresent != want || category != tc.category || (want && button != tc.button) {
			t.Fatalf("%+v: unexpected FCM data %v or aps %v", tc, req.Data, aps)
		}
		withFCM, withAPNs := PayloadSizes(msg)
		delete(msg.Data, "button")
		withoutFCM, withoutAPNs := PayloadSizes(msg)
		if want {
			// Category and button are both serialized, inside and outside aps.
			delta := len(`,"category":""`) + len(tc.category) + len(`,"button":""`) + len(tc.button)
			if withFCM-withoutFCM != delta || withAPNs-withoutAPNs != delta {
				t.Fatalf("%+v size changes: FCM %d APNs %d want %d", tc, withFCM-withoutFCM, withAPNs-withoutAPNs, delta)
			}
		} else if withFCM != withoutFCM || withAPNs != withoutAPNs {
			t.Fatalf("%+v: invalid action added bytes", tc)
		}
	}
}
