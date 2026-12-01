package apptest

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

func TestWhatsAppLinkKeepsExistingAccountAndEntitlements(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newHarnessWithPhoneSender(t, provider, withEnv("AUTH_DEMO_MODE", "false"),
		approvedEntitlements(), withIAP(t), scopedStoreDevices())
	mailer := withMailer(h)
	h.enableApprovedProducts()
	const email = "existing-owner@example.com"
	const phone = "+77011234567"
	device := map[string]any{"device_id": "linked-iphone-001", "platform": "ios", "locale": "ru"}

	config := h.do(http.MethodGet, "/api/v1/config", nil, nil)
	if mapAt(config, "features")["whatsapp_link"] != true {
		t.Fatalf("phone linking was not advertised: %s", config.raw)
	}
	mustStatus(t, h.requestEmailCode(email), http.StatusOK, "")
	first := h.do(http.MethodPost, "/api/v1/auth/email/otp/verify", map[string]any{
		"email": email, "code": mailer.last(t).Code, "device": device,
	}, nil)
	mustStatus(t, first, http.StatusOK, "")
	userID, access := first.str("user", "id"), first.str("access_token")
	h.consent(access)
	mustStatus(t, h.do(http.MethodPatch, "/api/v1/me", map[string]any{"display_name": "Existing profile"}, h.auth(access)), http.StatusOK, "")
	start := h.clock.Now()
	purchase := h.subscriptionTx(userID, "link-tx", "link-original", "pro_monthly", start, start.Add(30*24*time.Hour), nil)
	mustStatus(t, h.postApple(access, purchase), http.StatusOK, "")
	pack := h.addGrant(userID, domain.GrantPack, 20, start, nil, start)
	mustStatus(t, h.generate(access, "Сәлем"), http.StatusOK, "")
	before := h.do(http.MethodGet, "/api/v1/me", nil, h.auth(access))
	if mapAt(before, "usage")["unlimited"] != true || before.str("user", "verified_phone") != "" {
		t.Fatalf("wrong starting account state: %s", before.raw)
	}
	beforeSlot := h.proDeviceAuthorization(access, "mobile")
	beforeHistory := h.scalar(`SELECT COUNT(*) FROM ai_usage_events WHERE user_id=?`, userID)
	if beforeHistory != 1 {
		t.Fatalf("want a usage history row before linking, got %d", beforeHistory)
	}
	beforeCredits := h.do(http.MethodGet, "/api/v1/me/credits", nil, h.auth(access))

	provider.outcomes <- nil
	challenge := h.linkPhoneRequest(access, "8 (701) 123 45 67")
	mustStatus(t, challenge, http.StatusOK, "")
	if challenge.str("channel") != "whatsapp" || challenge.num("resend_after") != 60 || challenge.str("masked_identifier") == phone {
		t.Fatalf("wrong WhatsApp link challenge: %s", challenge.raw)
	}
	code := provider.next(t)
	linked := h.linkPhoneVerify(access, phone, code)
	mustStatus(t, linked, http.StatusOK, "")
	if linked.str("user", "id") != userID || linked.str("user", "email") != email || linked.str("user", "verified_phone") != phone {
		t.Fatalf("WhatsApp did not attach to the original account: %s", linked.raw)
	}
	for _, field := range []string{"profile", "subscription", "usage"} {
		if !reflect.DeepEqual(linked.body[field], before.body[field]) {
			t.Fatalf("link changed %s: before %v; after %v", field, before.body[field], linked.body[field])
		}
	}
	if h.proDeviceAuthorization(access, "mobile") != beforeSlot || h.scalar(`SELECT COUNT(*) FROM ai_usage_events WHERE user_id=?`, userID) != beforeHistory {
		t.Fatal("link changed the original device slot or usage history")
	}
	if got := h.do(http.MethodGet, "/api/v1/me/credits", nil, h.auth(access)); !reflect.DeepEqual(got.body, beforeCredits.body) {
		t.Fatalf("link changed credits: %s", got.raw)
	}
	mustStatus(t, h.linkPhoneRequest(access, "+77017654321"), http.StatusConflict, "CONFLICT")

	// Both verified credentials sign into the original account. A second iPhone
	// retains the paid plan with the finite purchased-pack allowance.
	h.clock.Advance(time.Minute)
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(phone, nil), http.StatusOK, "")
	second := h.do(http.MethodPost, "/api/v1/auth/verify-otp", map[string]any{
		"identifier": phone, "code": provider.next(t),
		"device": map[string]any{"device_id": "linked-iphone-002", "platform": "ios"},
	}, nil)
	mustStatus(t, second, http.StatusOK, "")
	if second.str("user", "id") != userID || second.str("user", "verified_phone") != phone || second.body["is_new_user"] != false ||
		!reflect.DeepEqual(second.body["subscription"], before.body["subscription"]) || mapAt(second, "usage")["unlimited"] != false {
		t.Fatalf("second device returned the wrong account or entitlement: user=%v usage=%v", second.body["user"], second.body["usage"])
	}
	paid := h.generate(second.str("access_token"), "Сәлем")
	mustStatus(t, paid, http.StatusOK, "")
	if paid.str("usage", "bucket") != domain.BucketPack || h.scalar(`SELECT units_remaining FROM credit_grants WHERE id=?`, pack.ID) != 19 {
		t.Fatalf("second device did not use the account's purchased pack: %s", paid.raw)
	}
	mustStatus(t, h.requestEmailCode(email), http.StatusOK, "")
	again := h.verifyEmailCode(email, mailer.last(t).Code)
	mustStatus(t, again, http.StatusOK, "")
	if again.str("user", "id") != userID || h.scalar(`SELECT COUNT(*) FROM users WHERE deleted_at IS NULL`) != 1 {
		t.Fatalf("link led to duplicated accounts: %s", again.raw)
	}
}

func TestWhatsAppLinkUnavailableWithoutWhatsAppProvider(t *testing.T) {
	h := newHarness(t, withEnv("AUTH_DEMO_MODE", "false"))
	mailer := withMailer(h)
	access := h.phoneLinkEmailSession("unavailable-link@example.com", mailer)
	config := h.do(http.MethodGet, "/api/v1/config", nil, nil)
	if mapAt(config, "features")["whatsapp_link"] != false {
		t.Fatalf("phone linking advertised without real WhatsApp delivery: %s", config.raw)
	}
	mustStatus(t, h.linkPhoneRequest(access, "+77011234567"), http.StatusServiceUnavailable, "AUTH_PROVIDER_UNAVAILABLE")
}

func TestWhatsAppLinkCodeIsBoundToAccountAndPurpose(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newHarnessWithPhoneSender(t, provider, withEnv("AUTH_DEMO_MODE", "false"))
	mailer := withMailer(h)
	first := h.phoneLinkEmailSession("link-one@example.com", mailer)
	second := h.phoneLinkEmailSession("link-two@example.com", mailer)
	const phone = "+77011234567"
	mustStatus(t, h.linkPhoneRequest("", phone), http.StatusUnauthorized, "UNAUTHORIZED")
	mustStatus(t, h.linkPhoneVerify("", phone, "1234"), http.StatusUnauthorized, "UNAUTHORIZED")
	mustStatus(t, h.linkPhoneRequest(first, "link-two@example.com"), http.StatusBadRequest, "INVALID_REQUEST")

	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(phone, nil), http.StatusOK, "")
	mustStatus(t, h.linkPhoneVerify(first, phone, provider.next(t)), http.StatusBadRequest, "INVALID_OTP")
	mustStatus(t, h.linkPhoneRequest(first, phone), http.StatusTooManyRequests, "OTP_RESEND_COOLDOWN")
	h.clock.Advance(time.Minute)
	provider.outcomes <- nil
	mustStatus(t, h.linkPhoneRequest(first, phone), http.StatusOK, "")
	code := provider.next(t)
	mustStatus(t, h.verifyWhatsAppCode(phone, code), http.StatusBadRequest, "INVALID_OTP")
	mustStatus(t, h.linkPhoneVerify(second, phone, code), http.StatusBadRequest, "INVALID_OTP")
	mustStatus(t, h.linkPhoneVerify(first, phone, code), http.StatusOK, "")
	mustStatus(t, h.linkPhoneVerify(first, phone, code), http.StatusBadRequest, "OTP_ALREADY_USED")
}

func TestWhatsAppLinkRefusesToMoveAPhoneFromAnotherAccount(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newHarnessWithPhoneSender(t, provider, withEnv("AUTH_DEMO_MODE", "false"))
	mailer := withMailer(h)
	const phone = "+77011234567"
	provider.outcomes <- nil
	mustStatus(t, h.requestWhatsAppCode(phone, nil), http.StatusOK, "")
	phoneAccount := h.verifyWhatsAppCode(phone, provider.next(t))
	mustStatus(t, phoneAccount, http.StatusOK, "")
	emailToken := h.phoneLinkEmailSession("other-owner@example.com", mailer)
	h.clock.Advance(time.Minute)
	provider.outcomes <- nil
	mustStatus(t, h.linkPhoneRequest(emailToken, phone), http.StatusOK, "")
	code := provider.next(t)
	mustStatus(t, h.linkPhoneVerify(emailToken, phone, "code"), http.StatusBadRequest, "INVALID_OTP")
	mustStatus(t, h.linkPhoneVerify(emailToken, phone, code), http.StatusConflict, "IDENTITY_ALREADY_LINKED")
	phoneID := phoneAccount.str("user", "id")
	if got := h.text(`SELECT user_id FROM auth_identities WHERE kind='phone' AND value=?`, phone); got != phoneID {
		t.Fatal("conflicting link changed the phone owner")
	}
	if got := h.text(`SELECT COALESCE(phone, '') FROM users WHERE email='other-owner@example.com'`); got != "" {
		t.Fatal("conflicting link changed the email account")
	}
	if h.scalar(`SELECT COUNT(*) FROM users WHERE deleted_at IS NULL`) != 2 {
		t.Fatal("conflicting link merged accounts")
	}
}

func TestWhatsAppLinkMayRetrySameCodeAfterFailedWrite(t *testing.T) {
	provider := newScriptedWhatsApp()
	h := newHarnessWithPhoneSender(t, provider, withEnv("AUTH_DEMO_MODE", "false"))
	mailer := withMailer(h)
	access := h.phoneLinkEmailSession("retry-link@example.com", mailer)
	const phone = "+77011234567"
	provider.outcomes <- nil
	mustStatus(t, h.linkPhoneRequest(access, phone), http.StatusOK, "")
	code := provider.next(t)

	// Fail at the second write, after the verified OTP and users.phone have
	// been updated. Both changes must roll back with the identity write.
	if _, err := h.db.Writer().Exec(`CREATE TRIGGER fail_phone_identity BEFORE INSERT ON auth_identities
		WHEN NEW.kind = 'phone' BEGIN SELECT RAISE(ABORT, 'test write failed'); END`); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, h.linkPhoneVerify(access, phone, code), http.StatusInternalServerError, "INTERNAL_ERROR")
	if _, err := h.db.Writer().Exec(`DROP TRIGGER fail_phone_identity`); err != nil {
		t.Fatal(err)
	}
	if got := h.text(`SELECT COALESCE(phone, '') FROM users WHERE email='retry-link@example.com'`); got != "" {
		t.Fatal("failed identity write left a partially attached phone")
	}
	res := h.linkPhoneVerify(access, phone, code)
	mustStatus(t, res, http.StatusOK, "")
	if res.str("user", "verified_phone") != phone {
		t.Fatalf("retry did not complete the phone attachment: %s", res.raw)
	}
}

func (h *harness) linkPhoneRequest(access, phone string) response {
	h.t.Helper()
	return h.do(http.MethodPost, "/api/v1/me/phone/otp/request",
		map[string]any{"phone": phone, "locale": "ru"}, h.auth(access))
}

func (h *harness) linkPhoneVerify(access, phone, code string) response {
	h.t.Helper()
	return h.do(http.MethodPost, "/api/v1/me/phone/otp/verify",
		map[string]any{"phone": phone, "code": code}, h.auth(access))
}

func (h *harness) phoneLinkEmailSession(email string, mailer *fakeMailer) string {
	h.t.Helper()
	mustStatus(h.t, h.requestEmailCode(email), http.StatusOK, "")
	res := h.verifyEmailCode(email, mailer.last(h.t).Code)
	mustStatus(h.t, res, http.StatusOK, "")
	return res.str("access_token")
}
