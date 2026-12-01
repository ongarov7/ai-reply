package apptest

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

type whatsAppTestSender func(context.Context, auth.Destination, string) error

func (whatsAppTestSender) Channel() string { return "whatsapp" }

func (f whatsAppTestSender) Send(ctx context.Context, dst auth.Destination, code string) error {
	return f(ctx, dst, code)
}

func TestWhatsAppOTPQueuesBeforeVerificationAndSignsIntoLegacyAccount(t *testing.T) {
	type delivery struct {
		destination auth.Destination
		code        string
	}
	sends := make(chan delivery, 1)
	accept := make(chan struct{})
	var once sync.Once
	allowSend := func() { once.Do(func() { close(accept) }) }
	defer allowSend()

	h := newHarnessWithPhoneSender(t, whatsAppTestSender(func(ctx context.Context, dst auth.Destination, code string) error {
		sends <- delivery{dst, code}
		select {
		case <-accept:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}), withEnv("AUTH_DEMO_MODE", "false"))
	h.authSvc.WithRandom(bytes.NewReader([]byte{0x00, 0x2a}))

	const phone = "+77011234567"
	legacy, err := h.store.CreateUser(context.Background(), domain.User{Phone: phone})
	if err != nil {
		t.Fatal(err)
	}
	settings := h.do(http.MethodGet, "/api/v1/config", nil, nil)
	features, _ := settings.body["features"].(map[string]any)
	if features["whatsapp_otp"] != true {
		t.Fatalf("WhatsApp sign-in not advertised: %s", settings.raw)
	}

	issue := make(chan response, 1)
	go func() {
		issue <- h.do(http.MethodPost, "/api/v1/auth/request-otp", map[string]any{
			"identifier": "8 (701) 123 45 67", "locale": "kk",
		}, nil)
	}()
	verify := func(code string) response {
		return h.do(http.MethodPost, "/api/v1/auth/verify-otp", map[string]any{
			"identifier": phone, "code": code,
			"device": map[string]any{"platform": "android", "installation_id": "test-installation"},
		}, nil)
	}

	select {
	case sent := <-sends:
		if sent.destination != (auth.Destination{Kind: "phone", Value: phone, Country: "KZ", Locale: "kk"}) || sent.code != "0042" {
			t.Fatalf("unexpected WhatsApp payload: %+v", sent)
		}
	case res := <-issue:
		t.Fatalf("issue returned before calling the sender: %d %s", res.status, res.raw)
	case <-time.After(5 * time.Second):
		t.Fatal("no WhatsApp delivery attempt")
	}
	mustStatus(t, verify("0042"), http.StatusBadRequest, "INVALID_OTP")
	early := h.do(http.MethodPost, "/api/v1/auth/request-otp", map[string]any{"identifier": phone}, nil)
	mustStatus(t, early, http.StatusTooManyRequests, "OTP_RESEND_COOLDOWN")
	if early.header.Get("Retry-After") != "60" {
		t.Fatalf("missing cooldown delay: %s", early.raw)
	}

	allowSend()
	res := <-issue
	mustStatus(t, res, http.StatusOK, "")
	if res.str("channel") != "whatsapp" || res.str("kind") != "phone" || res.num("resend_after") != 60 ||
		res.str("masked_identifier") == phone || res.num("expires_in") != 300 || res.body["demo_mode"] != false {
		t.Fatalf("invalid WhatsApp challenge: %s", res.raw)
	}
	var hash string
	if err := h.db.Reader().QueryRow("SELECT code_hash FROM otp_codes WHERE identity_value = ?", phone).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "h1:") || hash == "0042" {
		t.Fatal("the phone OTP was not stored as a versioned HMAC")
	}

	session := verify("0042")
	mustStatus(t, session, http.StatusOK, "")
	if session.str("user", "id") != legacy.ID || session.str("user", "verified_phone") != phone || session.str("access_token") == "" || session.body["is_new_user"] != false {
		t.Fatalf("legacy account not restored: %s", session.raw)
	}
	mustStatus(t, verify("0042"), http.StatusBadRequest, "OTP_ALREADY_USED")
}

func TestWhatsAppOTPDeliveryFailureInvalidatesCodeAndAllowsRetry(t *testing.T) {
	var calls atomic.Int32
	h := newHarnessWithPhoneSender(t, whatsAppTestSender(func(context.Context, auth.Destination, string) error {
		if calls.Add(1) == 1 {
			return errors.New("simulated delivery error")
		}
		return nil
	}), withEnv("AUTH_DEMO_MODE", "false"))
	h.authSvc.WithRandom(bytes.NewReader([]byte{0x00, 0x2a, 0x00, 0x2b}))

	const phone = "+77011234567"
	request := func() response {
		return h.do(http.MethodPost, "/api/v1/auth/request-otp", map[string]any{"identifier": phone}, nil)
	}
	verify := func(code string) response {
		return h.do(http.MethodPost, "/api/v1/auth/verify-otp", map[string]any{
			"identifier": phone, "code": code,
		}, nil)
	}

	mustStatus(t, request(), http.StatusServiceUnavailable, "AUTH_PROVIDER_UNAVAILABLE")
	mustStatus(t, verify("0042"), http.StatusBadRequest, "INVALID_OTP")
	mustStatus(t, request(), http.StatusOK, "")
	mustStatus(t, verify("0042"), http.StatusBadRequest, "INVALID_OTP")
	session := verify("0043")
	mustStatus(t, session, http.StatusOK, "")
	if session.body["is_new_user"] != true || h.scalar("SELECT COUNT(*) FROM auth_identities WHERE kind='phone' AND value='+77011234567' AND country='KZ'") != 1 {
		t.Fatalf("verified phone identity not created: %s", session.raw)
	}
}
