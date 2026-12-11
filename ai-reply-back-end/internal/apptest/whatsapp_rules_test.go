package apptest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/email"
)

const whatsAppTestPhone = "+77011234567"

// scriptedWhatsApp is a WhatsApp provider under the test's control: a message
// counts as handed to the provider when Send is called, and the send then
// waits for the outcome the test gives it.
type scriptedWhatsApp struct {
	sent     chan string
	outcomes chan error
	calls    atomic.Int32
}

func newScriptedWhatsApp() *scriptedWhatsApp {
	return &scriptedWhatsApp{sent: make(chan string, 16), outcomes: make(chan error, 16)}
}

func (*scriptedWhatsApp) Channel() string { return "whatsapp" }

func (p *scriptedWhatsApp) Send(ctx context.Context, _ auth.Destination, code string) error {
	p.calls.Add(1)
	p.sent <- code
	select {
	case err := <-p.outcomes:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Second):
		return errors.New("test provider: no outcome")
	}
}

// next — the code of the next message handed to the provider.
func (p *scriptedWhatsApp) next(t *testing.T) string {
	t.Helper()
	select {
	case code := <-p.sent:
		return code
	case <-time.After(5 * time.Second):
		t.Fatal("no WhatsApp message was sent")
		return ""
	}
}

func newWhatsAppHarness(t *testing.T, sender auth.Sender, random ...byte) *harness {
	t.Helper()
	h := newHarnessWithPhoneSender(t, sender, withEnv("AUTH_DEMO_MODE", "false"))
	h.authSvc.WithRandom(&lockedReader{r: bytes.NewReader(random)})
	return h
}

// lockedReader — the pinned code source, safe for parallel requests.
type lockedReader struct {
	mu sync.Mutex
	r  *bytes.Reader
}

func (l *lockedReader) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.r.Read(p)
}

func (h *harness) requestWhatsAppCode(identifier string, headers map[string]string) response {
	h.t.Helper()
	return h.do(http.MethodPost, "/api/v1/auth/request-otp",
		map[string]any{"identifier": identifier, "locale": "ru"}, headers)
}

func (h *harness) verifyWhatsAppCode(identifier, code string) response {
	h.t.Helper()
	return h.do(http.MethodPost, "/api/v1/auth/verify-otp", map[string]any{
		"identifier": identifier, "code": code,
		"device": map[string]any{"platform": "ios", "installation_id": "whatsapp-test"},
	}, nil)
}

func receive(t *testing.T, results <-chan response) response {
	t.Helper()
	select {
	case res := <-results:
		return res
	case <-time.After(5 * time.Second):
		t.Fatal("the request did not finish")
		return response{}
	}
}

func TestWhatsAppOTPResendWaitsSixtySecondsForEveryDeviceAndIP(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x2a, 0x00, 0x2b)

	provider.outcomes <- nil
	first := h.requestWhatsAppCode("+7 701 123 45 67", map[string]string{"X-Forwarded-For": "203.0.113.10"})
	mustStatus(t, first, http.StatusOK, "")
	if first.num("resend_after") != 60 {
		t.Fatalf("resend_after: %s", first.raw)
	}
	provider.next(t)

	// The same number, written differently and asked from other addresses, waits once.
	for _, step := range []struct {
		advance    time.Duration
		identifier string
		ip         string
		retry      int
	}{
		{0, "8 (701) 123-45-67", "198.51.100.7", 60},
		{30 * time.Second, "77011234567", "192.0.2.44", 30},
		{29 * time.Second, "007 701 123 4567", "203.0.113.99", 1},
	} {
		h.clock.Advance(step.advance)
		early := h.requestWhatsAppCode(step.identifier, map[string]string{"X-Forwarded-For": step.ip})
		mustStatus(t, early, http.StatusTooManyRequests, "OTP_RESEND_COOLDOWN")
		if early.header.Get("Retry-After") != strconv.Itoa(step.retry) ||
			int(early.num("error", "details", "retry_after_seconds")) != step.retry {
			t.Fatalf("%q: Retry-After %q, body %s", step.identifier, early.header.Get("Retry-After"), early.raw)
		}
	}

	h.clock.Advance(time.Second) // exactly 60 s after the first code
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	if code := provider.next(t); code != "0043" || provider.calls.Load() != 2 {
		t.Fatalf("second message: code %q, %d sends", code, provider.calls.Load())
	}
}

func TestWhatsAppOTPParallelRequestsSendOneMessage(t *testing.T) {
	provider := newScriptedWhatsApp()
	// Each parallel request draws a code before the atomic resend check.
	h := newWhatsAppHarness(t, provider, bytes.Repeat([]byte{0x00, 0x2a}, 8)...)

	formats := []string{"+77011234567", "8 701 123 45 67", "+7 (701) 123-45-67", "77011234567",
		"007 701 123 45 67", "+7-701-123-45-67", "8(701)1234567", "+7 7011234567"}
	results := make(chan response, len(formats))
	for _, identifier := range formats {
		go func() { results <- h.requestWhatsAppCode(identifier, nil) }()
	}
	provider.next(t) // one request reached the provider and waits for it
	for range len(formats) - 1 {
		res := receive(t, results)
		mustStatus(t, res, http.StatusTooManyRequests, "OTP_RESEND_COOLDOWN")
		if res.header.Get("Retry-After") != "60" {
			t.Fatalf("parallel request without the wait: %q %s", res.header.Get("Retry-After"), res.raw)
		}
	}
	provider.outcomes <- nil
	mustStatus(t, receive(t, results), http.StatusOK, "")
	if n := provider.calls.Load(); n != 1 {
		t.Fatalf("%d WhatsApp messages for one number", n)
	}
	if n := h.scalar(`SELECT COUNT(*) FROM otp_codes WHERE identity_value = ?`, whatsAppTestPhone); n != 1 {
		t.Fatalf("%d codes issued", n)
	}
}

func TestWhatsAppOTPKeepsLeadingZerosExpiresAfterFiveMinutesAndWorksOnce(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x07, 0x00, 0x2a)

	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	if code := provider.next(t); code != "0007" {
		t.Fatalf("code %q lost its leading zeros", code)
	}
	for _, wrong := range []string{"7", "07", "007", "00007"} {
		mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, wrong), http.StatusBadRequest, "INVALID_OTP")
	}
	h.clock.Advance(5*time.Minute - time.Second)
	mustStatus(t, h.verifyWhatsAppCode("8 701 123 45 67", "0007"), http.StatusOK, "")
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0007"), http.StatusBadRequest, "OTP_ALREADY_USED")

	h.clock.Advance(time.Minute)
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	if code := provider.next(t); code != "0042" {
		t.Fatalf("second code %q", code)
	}
	h.clock.Advance(5 * time.Minute)
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0042"), http.StatusBadRequest, "OTP_EXPIRED")
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0042"), http.StatusBadRequest, "OTP_EXPIRED")
}

func TestWhatsAppOTPParallelVerifyOpensOneSession(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x2a)
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	provider.next(t)

	const parallel = 5 // the attempt limit, so every request gets its guess counted
	results := make(chan response, parallel)
	for range parallel {
		go func() { results <- h.verifyWhatsAppCode(whatsAppTestPhone, "0042") }()
	}
	signedIn := 0
	for range parallel {
		switch res := receive(t, results); {
		case res.status == http.StatusOK:
			signedIn++
		case res.status == http.StatusBadRequest && res.errorCode() == "OTP_ALREADY_USED":
		default:
			t.Fatalf("unexpected answer: %d %s", res.status, res.raw)
		}
	}
	if signedIn != 1 {
		t.Fatalf("%d sessions from one code", signedIn)
	}
	if n := h.scalar(`SELECT COUNT(*) FROM users WHERE phone = ?`, whatsAppTestPhone); n != 1 {
		t.Fatalf("%d accounts for one number", n)
	}
}

func TestWhatsAppOTPResendReplacesTheOldCodeOnceDelivered(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x2a, 0x00, 0x2b)
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	provider.next(t)

	h.clock.Advance(time.Minute)
	resend := make(chan response, 1)
	go func() { resend <- h.requestWhatsAppCode(whatsAppTestPhone, nil) }()
	provider.next(t) // 0043 is with the provider, not yet confirmed
	usable := `SELECT COUNT(*) FROM otp_codes WHERE identity_value = ? AND channel = 'whatsapp' AND consumed_at IS NULL`
	if n := h.scalar(usable, whatsAppTestPhone); n != 1 {
		t.Fatal("the delivered code was closed before its replacement arrived")
	}
	provider.outcomes <- nil
	mustStatus(t, receive(t, resend), http.StatusOK, "")

	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0042"), http.StatusBadRequest, "INVALID_OTP")
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0043"), http.StatusOK, "")
	if n := h.scalar(`SELECT COUNT(*) FROM otp_codes WHERE identity_value = ? AND consumed_reason = 'superseded'`,
		whatsAppTestPhone); n != 1 {
		t.Fatalf("%d superseded codes", n)
	}
}

func TestWhatsAppOTPFailedResendKeepsTheDeliveredCodeAndCanBeRetried(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x2a, 0x00, 0x2b, 0x00, 0x2c)
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	provider.next(t)

	h.clock.Advance(time.Minute)
	provider.outcomes <- errors.New("simulated GREEN-API outage")
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusServiceUnavailable, "AUTH_PROVIDER_UNAVAILABLE")
	if code := provider.next(t); code != "0043" {
		t.Fatalf("failed code %q", code)
	}
	// The undelivered code opens nothing; the one already in WhatsApp still does.
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0043"), http.StatusBadRequest, "INVALID_OTP")
	first := h.verifyWhatsAppCode(whatsAppTestPhone, "0042")
	mustStatus(t, first, http.StatusOK, "")

	// The failed send holds back nothing: the next request goes out at once.
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	provider.next(t)
	again := h.verifyWhatsAppCode(whatsAppTestPhone, "0044")
	mustStatus(t, again, http.StatusOK, "")
	if again.str("user", "id") != first.str("user", "id") {
		t.Fatal("the retried code opened another account")
	}
}

func TestWhatsAppOTPSendFinishesAfterTheAppDisconnects(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x2a, 0x00, 0x2b)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.server.URL+"/api/v1/auth/request-otp",
		strings.NewReader(`{"identifier":"+77011234567","locale":"ru"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	gone := make(chan error, 1)
	go func() {
		res, err := h.server.Client().Do(req)
		if err == nil {
			res.Body.Close()
		}
		gone <- err
	}()
	provider.next(t) // GREEN-API has the message...
	cancel()         // ...and the app goes away before the answer
	if err := <-gone; err == nil {
		t.Fatal("the request was expected to be cancelled")
	}
	// Give the server time to see the disconnect: a send tied to the request
	// would be cancelled now. The fixed send does not care how long this is.
	time.Sleep(300 * time.Millisecond)
	provider.outcomes <- nil

	delivered := `SELECT COUNT(*) FROM otp_codes WHERE identity_value = ? AND channel = 'whatsapp' AND consumed_at IS NULL`
	for deadline := time.Now().Add(5 * time.Second); h.scalar(delivered, whatsAppTestPhone) != 1; {
		if time.Now().After(deadline) {
			t.Fatal("the send was not recorded after the disconnect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	early := h.requestWhatsAppCode(whatsAppTestPhone, nil)
	mustStatus(t, early, http.StatusTooManyRequests, "OTP_RESEND_COOLDOWN")
	if early.header.Get("Retry-After") != "60" {
		t.Fatalf("Retry-After %q", early.header.Get("Retry-After"))
	}
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0042"), http.StatusOK, "")
	if n := provider.calls.Load(); n != 1 {
		t.Fatalf("%d WhatsApp messages", n)
	}
}

func TestWhatsAppOTPReturningNumberOpensTheSameAccount(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newWhatsAppHarness(t, provider, 0x00, 0x2a, 0x00, 0x2b)

	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	provider.next(t)
	first := h.verifyWhatsAppCode(whatsAppTestPhone, "0042")
	mustStatus(t, first, http.StatusOK, "")
	if first.body["is_new_user"] != true {
		t.Fatalf("first sign-in: %s", first.raw)
	}
	mustStatus(t, h.do(http.MethodPost, "/api/v1/auth/logout",
		map[string]any{"refresh_token": first.str("refresh_token")}, nil), http.StatusOK, "")

	h.clock.Advance(time.Minute)
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode("8 (701) 123-45-67", nil), http.StatusOK, "")
	provider.next(t)
	again := h.verifyWhatsAppCode("+7 701 123 45 67", "0043")
	mustStatus(t, again, http.StatusOK, "")
	if again.str("user", "id") != first.str("user", "id") || again.body["is_new_user"] != false {
		t.Fatalf("returning number got another account: %s", again.raw)
	}
	if n := h.scalar(`SELECT COUNT(*) FROM users WHERE phone = ?`, whatsAppTestPhone); n != 1 {
		t.Fatalf("%d accounts", n)
	}
	if n := h.scalar(`SELECT COUNT(*) FROM auth_identities WHERE kind = 'phone' AND value = ?`, whatsAppTestPhone); n != 1 {
		t.Fatalf("%d phone identities", n)
	}
}

// The real GREEN-API sender against a local stand-in for the provider.
func TestWhatsAppOTPThroughAGreenAPIStub(t *testing.T) {
	const token = "test-green-api-token-4f7a9c"
	type call struct{ path, chatID, message string }
	calls := make(chan call, 8)
	var failNext atomic.Bool
	stub := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ChatID  string `json:"chatId"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls <- call{r.URL.Path, body.ChatID, body.Message}
		if failNext.Swap(false) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"idMessage":"BAE5F4886F6F2D05"}`))
	}))
	t.Cleanup(stub.Close)
	// The sender uses Go's default transport; let it trust the stub's certificate.
	previous := http.DefaultTransport
	http.DefaultTransport = stub.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	sender := auth.NewSender(config.Auth{OTPChannel: "whatsapp", GreenAPI: config.GreenAPI{
		URL: stub.URL, InstanceID: "1101000001", Token: token,
	}}, nil)
	h := newWhatsAppHarness(t, sender, 0x00, 0x2a, 0x00, 0x2b, 0x00, 0x2c)
	nextCall := func() call {
		t.Helper()
		select {
		case c := <-calls:
			return c
		case <-time.After(5 * time.Second):
			t.Fatal("GREEN-API was not called")
			return call{}
		}
	}

	mustStatus(t, h.requestWhatsAppCode("+7 701 123 45 67", nil), http.StatusOK, "")
	got := nextCall()
	if got.path != "/waInstance1101000001/sendMessage/"+token || got.chatID != "77011234567@c.us" ||
		got.message != "Код для входа в Reply AI: 0042. Никому не сообщайте этот код." {
		t.Fatalf("unexpected GREEN-API call: %+v", got)
	}
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0042"), http.StatusOK, "")

	h.clock.Advance(time.Minute)
	failNext.Store(true)
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusServiceUnavailable, "AUTH_PROVIDER_UNAVAILABLE")
	nextCall()
	mustStatus(t, h.requestWhatsAppCode(whatsAppTestPhone, nil), http.StatusOK, "")
	nextCall()
	mustStatus(t, h.verifyWhatsAppCode(whatsAppTestPhone, "0044"), http.StatusOK, "")

	logs := h.logs.String()
	if !strings.Contains(logs, "WhatsApp OTP delivery failed") || !strings.Contains(logs, `"alert":true`) {
		t.Fatal("a failed WhatsApp delivery must reach the operator")
	}
	for _, secret := range []string{token, "waInstance1101000001", "77011234567"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("the log holds %q", secret)
		}
	}
}

// heldMailer hands each mail to the provider at once and waits for the test
// to say how the send ended, like a slow Resend call.
type heldMailer struct {
	sent     chan email.OTPMessage
	outcomes chan error
}

func (m *heldMailer) SendOTP(ctx context.Context, msg email.OTPMessage) error {
	m.sent <- msg
	select {
	case err := <-m.outcomes:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// The same guard on the e-mail path: a disconnect during the send must not
// turn a mail the provider took into a failure that skips the 32 s wait.
func TestEmailOTPSendFinishesAfterTheAppDisconnects(t *testing.T) {
	h := newHarness(t)
	mailer := &heldMailer{sent: make(chan email.OTPMessage, 4), outcomes: make(chan error, 4)}
	h.authSvc.WithEmailSender(mailer)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.server.URL+"/api/v1/auth/email/otp/request",
		strings.NewReader(`{"email":"slow@example.com","locale":"ru"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	gone := make(chan error, 1)
	go func() {
		res, err := h.server.Client().Do(req)
		if err == nil {
			res.Body.Close()
		}
		gone <- err
	}()
	select {
	case <-mailer.sent:
	case <-time.After(5 * time.Second):
		t.Fatal("no mail was sent")
	}
	cancel()
	if err := <-gone; err == nil {
		t.Fatal("the request was expected to be cancelled")
	}
	time.Sleep(300 * time.Millisecond) // as in the WhatsApp test above
	mailer.outcomes <- nil

	open := `SELECT COUNT(*) FROM otp_codes WHERE identity_value = 'slow@example.com' AND consumed_at IS NULL`
	for deadline := time.Now().Add(5 * time.Second); h.scalar(open) != 1; {
		if time.Now().After(deadline) {
			t.Fatal("the mailed code was not kept after the disconnect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	early := h.requestEmailCode("slow@example.com")
	mustStatus(t, early, http.StatusTooManyRequests, "OTP_RESEND_COOLDOWN")
	if early.header.Get("Retry-After") != "32" || len(mailer.sent) != 0 {
		t.Fatalf("second mail inside the cooldown: Retry-After %q", early.header.Get("Retry-After"))
	}
}
