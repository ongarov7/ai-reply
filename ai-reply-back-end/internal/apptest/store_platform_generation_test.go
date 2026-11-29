package apptest

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/audio/audiotest"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/legal"
)

func TestStorePlatformGenerationUsesSharedPacksAtLimitedRate(t *testing.T) {
	h := newLegacyScreenshotHarness(t, approvedEntitlements(), withIAP(t), legacyProDevices(),
		withEnv("PRO_STORE_PLATFORM_SCOPE_ENABLED", "true"))
	h.enableApprovedProducts()
	const address = "platform-usage@example.com"
	ios, _ := h.signInProDevice(address, "scoped-ios-001", "ios", "")
	start := h.clock.Now()
	purchase := h.subscriptionTx(ios.userID, "scoped-ios-tx", "scoped-ios-original", "pro_monthly", start, start.Add(30*24*time.Hour), nil)
	mustStatus(t, h.postApple(ios.access, purchase), http.StatusOK, "")
	pack := h.addGrant(ios.userID, domain.GrantPack, 20, start, nil, start)
	mac, _ := h.signInProDevice(address, "scoped-mac-001", "macos", "")
	windows, _ := h.signInProDevice(address, "scoped-win-001", "windows", "")
	packLeft := func() int { return h.scalar(`SELECT units_remaining FROM credit_grants WHERE id=?`, pack.ID) }

	phoneReply := h.generate(ios.access, "Сәлем")
	mustStatus(t, phoneReply, http.StatusOK, "")
	if phoneReply.str("usage", "bucket") != domain.BucketUnlimited || packLeft() != 20 {
		t.Fatalf("same-platform generation spent purchased credits: %s", phoneReply.raw)
	}
	macReply := h.replyTo(mac.access, map[string]any{"platform": "ios"}, map[string]string{"X-Platform": "ios"})
	mustStatus(t, macReply, http.StatusOK, "")
	if macReply.str("usage", "bucket") != domain.BucketPack || mapAt(macReply, "usage")["unlimited"] != false || packLeft() != 19 {
		t.Fatalf("Mac reply did not spend exactly one purchased credit: %s", macReply.raw)
	}

	mustStatus(t, h.saveAIContext(ios.access, florist(), 0), http.StatusOK, "")
	contextPrice := h.do(http.MethodGet, "/api/v1/me/ai-context", nil, h.auth(mac.access))
	mustStatus(t, contextPrice, http.StatusOK, "")
	if contextPrice.num("cost", "general") != 2 || mapAt(contextPrice, "pricing")["unlimited"] != false {
		t.Fatalf("Mac context prices did not reflect pack fallback: %s", contextPrice.raw)
	}
	compose := h.compose(mac.access, map[string]any{"instruction": "Әріптесімді құттықта", "language": "kk", "platform": "macos"})
	mustStatus(t, compose, http.StatusOK, "")
	if compose.str("usage", "bucket") != domain.BucketPack || compose.num("units") != 2 || packLeft() != 17 {
		t.Fatalf("Mac compose did not pay the normal context price: %s", compose.raw)
	}
	// Keep the final-credit race at one unit per request.
	mustStatus(t, h.saveAIContext(ios.access, map[string]any{"enabled": false}, 1), http.StatusOK, "")
	shot := h.screenshotReply(mac.access, screenshotBody(nil), "scoped-mac-shot-001")
	mustStatus(t, shot, http.StatusOK, "")
	if shot.str("usage", "bucket") != domain.BucketPack || mapAt(shot, "quote")["unlimited"] != false || packLeft() != 16 {
		t.Fatalf("screenshot generation escaped limited pricing: %s", shot.raw)
	}
	for range 15 {
		mustStatus(t, h.generate(mac.access, "Сәлем"), http.StatusOK, "")
	}

	type attempt struct {
		device session
		key    string
		result response
	}
	const requests = 8
	startRace := make(chan struct{})
	results := make(chan attempt, requests)
	var wg sync.WaitGroup
	before := h.providerCalls()
	for i := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			device := mac
			if i%2 == 1 {
				device = windows
			}
			key := fmt.Sprintf("scoped-pack-race-%02d", i)
			<-startRace
			results <- attempt{device: device, key: key, result: h.generateWithKey(device.access, "Сәлем", key)}
		}()
	}
	close(startRace)
	wg.Wait()
	close(results)
	var winner attempt
	for out := range results {
		if out.result.status != http.StatusOK {
			mustStatus(t, out.result, http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
			continue
		}
		if winner.key != "" || out.result.str("usage", "bucket") != domain.BucketPack {
			t.Fatalf("more than one request won or generation bypassed the pack: %s", out.result.raw)
		}
		winner = out
	}
	if winner.key == "" || packLeft() != 0 || h.providerCalls() != before+1 {
		t.Fatal("the final purchased credit was not reserved atomically")
	}
	before = h.providerCalls()
	mustStatus(t, h.generateWithKey(winner.device.access, "Сәлем", winner.key), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	mustStatus(t, h.compose(mac.access, map[string]any{"instruction": "Құттықта"}), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	image := map[string]any{"data": screenshotPNG(t, 200, 400)}
	imageRequest := map[string]any{"mode": "image", "image_consent": legal.ScreenshotConsentVersion, "image": image, "max_units": 5}
	mustStatus(t, h.screenshotReply(mac.access, imageRequest, "platform-empty-img-0001"), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	mustStatus(t, h.polish(mac.access, map[string]any{"text": polishNote}), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	mustStatus(t, h.transcribe(mac.access, audiotest.M4A(2*time.Second, nil), voiceFields()), http.StatusTooManyRequests, "DAILY_LIMIT_REACHED")
	if h.providerCalls() != before || h.provider.counts != 0 || len(h.speech.requests()) != 0 ||
		h.scalar(`SELECT replays FROM usage_reservations WHERE user_id=? AND idempotency_key=?`, ios.userID, winner.key) != 0 ||
		h.scalar(`SELECT COUNT(*) FROM credit_ledger WHERE grant_id=? AND entry='consume'`, pack.ID) != 20 {
		t.Fatal("a zero-balance request reached a provider or altered the ledger")
	}
	mustStatus(t, h.generate(ios.access, "Сәлем"), http.StatusOK, "")
}
