package apptest

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/audio/audiotest"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// The owner's rule for unlimited access (29 November 2026): an App Store iOS
// purchase works on one iPhone, a website purchase on one computer, a Google
// Play purchase on one Android phone at a time. Another platform or an extra
// device gets no unlimited generation, refused before any provider call.

// refusalPlatforms — details.pro_platforms of an error response.
func refusalPlatforms(r response) []string {
	var out []string
	values, _ := mapAt(r, "error", "details")["pro_platforms"].([]any)
	for _, v := range values {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

func mustOtherPlatform(t *testing.T, r response, platforms ...string) {
	t.Helper()
	mustStatus(t, r, http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	if r.str("error", "details", "reason") != "pro_other_platform" || !slices.Equal(refusalPlatforms(r), platforms) {
		t.Fatalf("the refusal does not say where unlimited works (want %v): %s", platforms, r.raw)
	}
}

func TestWebsiteUnlimitedWorksOnOneComputerOnly(t *testing.T) {
	h := newHarness(t, approvedEntitlements(), scopedStoreDevices())
	const address = "web-pro-computer@example.com"
	ios, _ := h.signInProDevice(address, "web-pro-ios", "ios", "")
	android, _ := h.signInProDevice(address, "web-pro-android", "android", "")
	mac, _ := h.signInProDevice(address, "web-pro-mac", "macos", "")
	windows, _ := h.signInProDevice(address, "web-pro-windows", "windows", "")
	now := h.clock.Now()
	h.bankPro("web-pro-order", ios.userID, now.Add(-time.Hour), now.Add(30*24*time.Hour))

	before := h.providerCalls()
	for _, phone := range []session{ios, android} {
		mustOtherPlatform(t, h.generate(phone.access, "Сәлем"), "desktop")
		usage := h.do(http.MethodGet, "/api/v1/me/usage", nil, h.auth(phone.access))
		mustStatus(t, usage, http.StatusOK, "")
		if usage.body["unlimited"] != false {
			t.Fatalf("a phone is shown website Pro as unlimited: %s", usage.raw)
		}
	}
	if h.providerCalls() != before {
		t.Fatal("a phone reached the provider on a website purchase")
	}
	first := h.generate(windows.access, "Сәлем")
	mustStatus(t, first, http.StatusOK, "")
	if first.str("usage", "bucket") != domain.BucketUnlimited {
		t.Fatalf("the first computer did not get unlimited: %s", first.raw)
	}
	before = h.providerCalls()
	mustStatus(t, h.generate(mac.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	// Signing in again with another device ID is another computer.
	again, _ := h.signInProDevice(address, "web-pro-mac-again", "macos", "")
	mustStatus(t, h.generate(again.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	if h.providerCalls() != before {
		t.Fatal("a second computer reached the provider")
	}
	mustStatus(t, h.generate(windows.access, "Сәлем"), http.StatusOK, "")
	if h.scalar(`SELECT COUNT(*) FROM pro_device_authorizations WHERE user_id=? AND revoked_at IS NULL AND slot_key='web'`, ios.userID) != 1 ||
		h.scalar(`SELECT COUNT(*) FROM pro_device_authorizations WHERE user_id=? AND category='mobile'`, ios.userID) != 0 {
		t.Fatal("website Pro must hold exactly one computer and no phone")
	}

	// A purchased pack still pays for a reply on the other devices.
	pack := h.addGrant(ios.userID, domain.GrantPack, 1, h.clock.Now(), nil, h.clock.Now())
	paid := h.generate(android.access, "Сәлем")
	mustStatus(t, paid, http.StatusOK, "")
	if paid.str("usage", "bucket") != domain.BucketPack || h.scalar(`SELECT units_remaining FROM credit_grants WHERE id=?`, pack.ID) != 0 {
		t.Fatalf("the phone did not pay with the purchased pack: %s", paid.raw)
	}
}

func TestWebsiteUnlimitedKeepsTheEarlierComputer(t *testing.T) {
	h := newHarness(t, approvedEntitlements(), scopedStoreDevices())
	const address = "web-pro-earlier-computer@example.com"
	mac, macSession := h.signInProDevice(address, "web-pro-old-mac", "macos", "")
	windows, _ := h.signInProDevice(address, "web-pro-new-windows", "windows", "")
	// The Mac held the account-wide computer slot before platform scoping.
	if _, _, err := h.store.ClaimProDevice(context.Background(), mac.userID, macSession.str("device_id"), "desktop", "macos", "", h.clock.Now()); err != nil {
		t.Fatal(err)
	}
	now := h.clock.Now()
	h.bankPro("web-pro-earlier-order", mac.userID, now.Add(-time.Hour), now.Add(30*24*time.Hour))

	before := h.providerCalls()
	mustStatus(t, h.generate(windows.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	if h.providerCalls() != before {
		t.Fatal("a new computer took the earlier computer's place")
	}
	kept := h.generate(mac.access, "Сәлем")
	mustStatus(t, kept, http.StatusOK, "")
	if kept.str("usage", "bucket") != domain.BucketUnlimited ||
		h.text(`SELECT slot_key FROM pro_device_authorizations WHERE device_id=?`, macSession.str("device_id")) != domain.ProSlotWebDesktop {
		t.Fatalf("the earlier computer did not keep website Pro: %s", kept.raw)
	}
	mustStatus(t, h.generate(windows.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
}

func TestStorePurchasesStayOnTheirPlatformsNextToWebsitePro(t *testing.T) {
	h := newHarness(t, approvedEntitlements(), withIAP(t), scopedStoreDevices())
	h.enableApprovedProducts()
	const address = "web-and-store-pro@example.com"
	ios, _ := h.signInProDevice(address, "both-pro-ios", "ios", "")
	android, _ := h.signInProDevice(address, "both-pro-android", "android", "")
	mac, _ := h.signInProDevice(address, "both-pro-mac", "macos", "")
	windows, _ := h.signInProDevice(address, "both-pro-windows", "windows", "")
	now := h.clock.Now()
	apple := h.subscriptionTx(ios.userID, "both-pro-tx", "both-pro-root", "pro_monthly", now, now.Add(30*24*time.Hour), nil)
	mustStatus(t, h.postApple(ios.access, apple), http.StatusOK, "")
	h.bankPro("both-pro-order", ios.userID, now.Add(-time.Hour), now.Add(30*24*time.Hour))

	// The Android phone asks first: neither purchase is for Android, so it
	// cannot take the phone place of the App Store purchase.
	before := h.providerCalls()
	mustOtherPlatform(t, h.generate(android.access, "Сәлем"), "ios", "desktop")
	if h.providerCalls() != before {
		t.Fatal("Android reached the provider on App Store and website purchases")
	}
	for _, device := range []session{ios, mac} {
		res := h.generate(device.access, "Сәлем")
		mustStatus(t, res, http.StatusOK, "")
		if res.str("usage", "bucket") != domain.BucketUnlimited {
			t.Fatalf("a covered device did not get unlimited: %s", res.raw)
		}
	}
	mustStatus(t, h.generate(windows.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	mustOtherPlatform(t, h.generate(android.access, "Сәлем"), "ios", "desktop")
}

func TestGooglePlayUnlimitedServesOneAndroidAtATime(t *testing.T) {
	h := googleHarness(t, scopedStoreDevices())
	h.enableApprovedProducts()
	const address = "play-pro-one-android@example.com"
	first, _ := h.signInProDevice(address, "play-pro-first", "android", "")
	second, _ := h.signInProDevice(address, "play-pro-second", "android", "")
	// Five sign-ins per address and hour pass the OTP limit.
	ios, _ := h.signInProDevice(address, "play-pro-ios", "ios", "")
	token := playToken(982)
	h.playSubscription(first.userID, googlePro, token, h.clock.Now().Add(30*24*time.Hour), nil)
	mustStatus(t, h.postGoogle(first.access, googlePro, token), http.StatusOK, "")

	unlimited := h.generate(first.access, "Сәлем")
	mustStatus(t, unlimited, http.StatusOK, "")
	if unlimited.str("usage", "bucket") != domain.BucketUnlimited {
		t.Fatalf("the buying phone did not get unlimited: %s", unlimited.raw)
	}
	before := h.providerCalls()
	mustStatus(t, h.generate(second.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	// Restoring the purchase, signing in again with a new device ID or with
	// a signed installation does not make the second phone the owner.
	mustStatus(t, h.postGoogle(second.access, googlePro, token), http.StatusOK, "")
	mustStatus(t, h.generate(second.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	renamed, _ := h.signInProDevice(address, "play-pro-second-renamed", "android", "")
	mustStatus(t, h.generate(renamed.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	installed, _ := h.signInProDevice(address, "play-pro-second-installed", "android", installID(983))
	// A session with a signed installation keeps the strict 403.
	mustStatus(t, h.generate(installed.access, "Сәлем"), http.StatusForbidden, "PRO_DEVICE_LIMIT_REACHED")
	mustOtherPlatform(t, h.generate(ios.access, "Сәлем"), "android")
	if h.providerCalls() != before {
		t.Fatal("an extra device reached the provider on one Google Play purchase")
	}
	mustStatus(t, h.generate(first.access, "Сәлем"), http.StatusOK, "")

	// The owner can move unlimited to the new phone by releasing the old one.
	release := h.do(http.MethodDelete, "/api/v1/me/pro-devices/"+h.proDeviceAuthorization(first.access, "mobile"), nil, h.auth(first.access))
	mustStatus(t, release, http.StatusOK, "")
	moved := h.generate(second.access, "Сәлем")
	mustStatus(t, moved, http.StatusOK, "")
	if moved.str("usage", "bucket") != domain.BucketUnlimited {
		t.Fatalf("the released place did not move to the new phone: %s", moved.raw)
	}
	if res := h.generate(first.access, "Сәлем"); res.status == http.StatusOK {
		t.Fatalf("the released phone kept unlimited: %s", res.raw)
	}
}

func TestPlatformRefusalSaysWhereUnlimitedWorksOnEveryPaidRoute(t *testing.T) {
	h := newLegacyScreenshotHarness(t, approvedEntitlements(), withIAP(t), scopedStoreDevices())
	h.enableApprovedProducts()
	const address = "platform-refusal-details@example.com"
	ios, _ := h.signInProDevice(address, "refusal-ios", "ios", "")
	android, _ := h.signInProDevice(address, "refusal-android", "android", "")
	now := h.clock.Now()
	apple := h.subscriptionTx(ios.userID, "refusal-tx", "refusal-root", "pro_monthly", now, now.Add(30*24*time.Hour), nil)
	mustStatus(t, h.postApple(ios.access, apple), http.StatusOK, "")

	before := h.providerCalls()
	mustOtherPlatform(t, h.generate(android.access, "Сәлем"), "ios")
	mustOtherPlatform(t, h.compose(android.access, map[string]any{"instruction": "Әріптесімді құттықта", "language": "kk"}), "ios")
	mustOtherPlatform(t, h.screenshotReply(android.access, screenshotBody(map[string]any{"platform": "android"}), "refusal-shot-0001"), "ios")
	mustOtherPlatform(t, h.polish(android.access, map[string]any{"text": polishNote, "input_language": "ru"}), "ios")
	mustOtherPlatform(t, h.transcribe(android.access, audiotest.M4A(2*time.Second, nil), voiceFields()), "ios")
	if h.providerCalls() != before || len(h.speech.requests()) != 0 {
		t.Fatal("a refused platform reached a provider")
	}
	refused := h.generate(android.access, "Сәлем")
	if refused.num("error", "details", "daily_limit") != 0 || refused.str("error", "details", "resets_at") == "" {
		t.Fatalf("published apps lost the limit counters they read: %s", refused.raw)
	}
	mustStatus(t, h.generate(ios.access, "Сәлем"), http.StatusOK, "")
}
