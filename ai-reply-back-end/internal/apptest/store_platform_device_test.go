package apptest

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/iap/appstore/appstoretest"
)

func scopedStoreDevices() harnessOption {
	return func(env map[string]string) {
		legacyProDevices()(env)
		env["PRO_STORE_PLATFORM_SCOPE_ENABLED"] = "true"
	}
}

func TestVerifiedMacSubscriptionKeepsOneRegisteredMacAcrossRenewal(t *testing.T) {
	const macBundle = "kz.ai-reply.desktop"
	h := newHarness(t, approvedEntitlements(), withIAP(t), scopedStoreDevices(), withEnv("APPLE_IAP_MACOS_BUNDLE_ID", macBundle))
	h.enableApprovedProducts()
	const address = "scoped-mac-lineage@example.com"
	ios, _ := h.signInProDevice(address, "mac-lineage-ios", "ios", "")
	windows, win := h.signInProDevice(address, "mac-lineage-win", "windows", "")
	mac1, _ := h.signInProDevice(address, "mac-lineage-one", "macos", "")
	mac2, _ := h.signInProDevice(address, "mac-lineage-two", "macos", "")
	if _, _, err := h.store.ClaimProDevice(context.Background(), windows.userID, win.str("device_id"), "desktop", "windows", "", h.clock.Now()); err != nil {
		t.Fatal(err)
	}

	buyMac := func(actor session, txID, rootID string, endsAt time.Time) {
		t.Helper()
		tx := h.subscriptionTx(actor.userID, txID, rootID, "pro_monthly", h.clock.Now(), endsAt,
			func(tx *appstoretest.Transaction) { tx.BundleID = macBundle })
		mustStatus(t, h.postApple(actor.access, tx), http.StatusOK, "")
	}
	firstExpiry := h.clock.Now().Add(5 * time.Minute)
	// Verify using an iOS session so neither Mac has already claimed the slot
	// before the race. The verified bundle determines the purchase's platform.
	buyMac(ios, "mac-paid-one", "first-mac-purchase", firstExpiry)
	if platform := h.text(`SELECT platform FROM apple_subscriptions WHERE original_transaction_id='first-mac-purchase'`); platform != "macos" {
		t.Fatalf("signed Mac purchase persisted as %q", platform)
	}
	results := make([]response, 2)
	before := h.providerCalls()
	var wg sync.WaitGroup
	for i, mac := range []session{mac1, mac2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = h.generate(mac.access, "Сәлем")
		}()
	}
	wg.Wait()
	if results[0].status != http.StatusOK {
		results[0], results[1] = results[1], results[0]
		mac1, mac2 = mac2, mac1
	}
	mustStatus(t, results[0], http.StatusOK, "")
	mustStatus(t, results[1], http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	if h.providerCalls() != before+1 || results[0].str("usage", "bucket") != domain.BucketUnlimited {
		t.Fatal("exactly one registered Mac should use the subscription")
	}
	mustStatus(t, h.generate(windows.access, "Сәлем"), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	pack := h.addGrant(ios.userID, domain.GrantPack, 1, h.clock.Now(), nil, h.clock.Now())
	paid := h.generate(mac2.access, "Сәлем")
	mustStatus(t, paid, http.StatusOK, "")
	if paid.str("usage", "bucket") != domain.BucketPack || h.scalar(`SELECT units_remaining FROM credit_grants WHERE id=?`, pack.ID) != 0 {
		t.Fatalf("second Mac did not exhaust the shared pack: %s", paid.raw)
	}
	before = h.providerCalls()
	mustStatus(t, h.generate(mac2.access, "Сәлем"), http.StatusConflict, "PRO_DEVICE_LIMIT_REACHED")
	if h.providerCalls() != before {
		t.Fatal("second Mac with no credits called the provider")
	}

	// During a lapse, another paid Mac subscription is independently usable.
	// Renewal of the first original transaction keeps its first Mac.
	h.clock.Advance(6 * time.Minute)
	buyMac(mac2, "mac-paid-two", "second-mac-purchase", h.clock.Now().Add(time.Hour))
	mustStatus(t, h.generate(mac2.access, "Сәлем"), http.StatusOK, "")
	buyMac(mac2, "mac-paid-renewal", "first-mac-purchase", h.clock.Now().Add(time.Hour))
	mustStatus(t, h.generate(mac1.access, "Сәлем"), http.StatusOK, "")
	if h.scalar(`SELECT COUNT(DISTINCT authorization_id) FROM pro_mac_subscription_devices`) != 2 {
		t.Fatal("independent subscriptions did not retain independent Mac owners")
	}
}

func TestVerifiedAppleAndGoogleSubscriptionsKeepIndependentMobileOwners(t *testing.T) {
	h := googleHarness(t, scopedStoreDevices())
	h.enableApprovedProducts()
	const address = "scoped-dual-mobile@example.com"
	ios, phone := h.signInProDevice(address, "scoped-dual-ios", "ios", "")
	android, _ := h.signInProDevice(address, "scoped-dual-android", "android", "")
	// Simulate the existing iPhone authorization before platform scoping.
	if _, _, err := h.store.ClaimProDevice(context.Background(), ios.userID, phone.str("device_id"), "mobile", "ios", "", h.clock.Now()); err != nil {
		t.Fatal(err)
	}
	now := h.clock.Now()
	newApple := h.subscriptionTx(ios.userID, "dual-ios-tx", "dual-ios-root", "pro_monthly", now, now.Add(time.Hour), nil)
	mustStatus(t, h.postApple(ios.access, newApple), http.StatusOK, "")
	mustStatus(t, h.generate(android.access, "Сәлем"), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	token := playToken(981)
	h.playSubscription(android.userID, googlePro, token, h.clock.Now().Add(time.Hour), nil)
	mustStatus(t, h.postGoogle(android.access, googlePro, token), http.StatusOK, "")
	for _, actor := range []session{ios, android} {
		generated := h.generate(actor.access, "Сәлем")
		mustStatus(t, generated, http.StatusOK, "")
		if generated.str("usage", "bucket") != domain.BucketUnlimited {
			t.Fatalf("matching mobile store did not grant unlimited: %s", generated.raw)
		}
	}
	mac, collision := h.signInProDevice(address, phone.str("device_id"), "macos", "")
	if collision.str("device_id") == phone.str("device_id") {
		t.Fatal("Mac sign-in reused the reserved iOS registration")
	}
	mustStatus(t, h.generate(mac.access, "Сәлем"), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	mustStatus(t, h.generate(ios.access, "Сәлем"), http.StatusOK, "")
}

func TestUnidentifiedHistoricalAppleSubscriptionIsFlaggedAndKeepsAccess(t *testing.T) {
	h := newHarness(t, approvedEntitlements(), withIAP(t), scopedStoreDevices())
	h.enableApprovedProducts()
	const address = "unidentified-store-platform@example.com"
	ios, _ := h.signInProDevice(address, "unknown-store-ios", "ios", "")
	apple := h.subscriptionTx(ios.userID, "unknown-store-tx", "unknown-store-root", "pro_monthly", h.clock.Now(), h.clock.Now().Add(time.Hour), nil)
	mustStatus(t, h.postApple(ios.access, apple), http.StatusOK, "")
	// A pre-migration product outside the known shipped iOS IDs may lack
	// provenance. Its old device policy remains until evidence is available.
	h.exec(`UPDATE apple_subscriptions SET platform='' WHERE original_transaction_id='unknown-store-root'`)
	mac, _ := h.signInProDevice(address, "unknown-store-mac", "macos", "")
	mustStatus(t, h.generate(mac.access, "Сәлем"), http.StatusOK, "")
	if !strings.Contains(h.logs.String(), "unidentified store subscription platform requires review") {
		t.Fatal("unidentified legacy entitlement was not flagged")
	}
}
