package push

import (
	"testing"
	"time"
)

func TestAndroidGiveawayImage(t *testing.T) {
	const production = "https://ai-reply.kz/static/giveaway.jpg"
	const sandbox = "https://ai-reply.kz/sandbox/static/giveaway.jpg"
	for _, tc := range []struct{ category, url, want string }{
		{"marketing", production, production},
		{"marketing", sandbox, sandbox},
		{"marketing", "https://example.com/static/giveaway.jpg", ""},
		{"marketing", production + "?customer=test", ""},
		{"system", production, ""},
		{"marketing", "", ""},
	} {
		m := Message{Category: tc.category, Data: map[string]string{"marketing_image": tc.url}}
		got := buildFCMMessage("token", m, time.Now()).Message.Android.Notification.Image
		if got != tc.want {
			t.Errorf("category=%s url=%q: got %q, want %q", tc.category, tc.url, got, tc.want)
		}
	}
}
