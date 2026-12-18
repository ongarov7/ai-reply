package apptest

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/iap/googleplay"
)

func TestGooglePackReceiptWaitsForPaymentAndSendsOnce(t *testing.T) {
	h := newHarness(t, withIAP(t), withEnv("GOOGLE_PLAY_ACCEPT_TEST", "true"))
	h.openIAP()
	const address = "google-pack-receipt@example.com"
	s, _ := h.signInOn(address, "android")
	h.setPreferredLanguage(s.access, "ru")
	mustStatus(t, h.do(http.MethodPut, "/api/v1/me/notification-preferences",
		map[string]any{"preferences": map[string]bool{"subscription": false}}, h.auth(s.access)), http.StatusOK, "")
	token := playToken(801)
	h.playPurchase(s.userID, packGoogle, token, func(p *googleplay.ProductPurchase) {
		p.PurchaseState = googleplay.StatePending
	})
	mustStatus(t, h.postGoogle(s.access, packGoogle, token), http.StatusAccepted, "")
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPPackReceipt, 0)

	h.play.Update(packGoogle, token, func(p *googleplay.ProductPurchase) {
		p.PurchaseState = googleplay.StatePurchased
	})
	first := h.postGoogle(s.access, packGoogle, token)
	mustStatus(t, first, http.StatusOK, "")
	if first.str("status") != "granted" || len(h.mail.messages()) != 0 {
		t.Fatal("grant must succeed before the background mail dispatch starts")
	}
	replay := h.postGoogle(s.access, packGoogle, token)
	mustStatus(t, replay, http.StatusOK, "")
	if replay.str("status") != "already_granted" {
		t.Fatalf("replayed purchase = %s", replay.raw)
	}
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPPackReceipt, 1)
	assertGoogleReceiptMessages(h, address, domain.TypeIAPPackReceipt+" ru", 1)

	license := playToken(802)
	h.playPurchase(s.userID, packGoogle, license, func(p *googleplay.ProductPurchase) {
		p.PurchaseType = new(int)
	})
	licensePurchase := h.postGoogle(s.access, packGoogle, license)
	mustStatus(t, licensePurchase, http.StatusOK, "")
	if licensePurchase.str("status") != "granted" {
		t.Fatalf("license purchase = %s", licensePurchase.raw)
	}

	voided := playToken(803)
	h.playPurchase(s.userID, packGoogle, voided, nil)
	h.play.Void(googleplay.VoidedPurchase{
		PurchaseToken: voided, OrderID: h.play.Purchase(packGoogle, voided).OrderID,
		VoidedTimeMillis: itoa(h.clock.Now().UnixMilli()), VoidedReason: 1,
	})
	if _, err := h.iap.PollVoided(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, h.postGoogle(s.access, packGoogle, voided), http.StatusBadRequest, "PURCHASE_INVALID")
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPPackReceipt, 1)
	assertGoogleReceiptMessages(h, address, domain.TypeIAPPackReceipt+" ru", 1)
}

func TestGooglePackReceiptSkipsDispatchIfRefundedAfterGrant(t *testing.T) {
	h := newHarness(t, withIAP(t))
	h.openIAP()
	s, _ := h.signInOn("google-refunded-receipt@example.com", "android")
	token := playToken(807)
	h.playPurchase(s.userID, packGoogle, token, nil)
	mustStatus(t, h.postGoogle(s.access, packGoogle, token), http.StatusOK, "")
	if n := h.notices(s.userID, domain.TypeIAPPackReceipt); n != 1 {
		t.Fatalf("queued receipts before refund = %d, want 1", n)
	}
	h.play.Void(googleplay.VoidedPurchase{
		PurchaseToken: token, OrderID: h.play.Purchase(packGoogle, token).OrderID,
		VoidedTimeMillis: itoa(h.clock.Now().UnixMilli()), VoidedReason: 1,
	})
	if n, err := h.iap.PollVoided(context.Background()); err != nil || n != 1 {
		t.Fatalf("voided purchase poll = %d, %v", n, err)
	}
	h.tick()
	if n := len(h.mail.messages()); n != 0 {
		t.Fatalf("refund before dispatch sent %d emails", n)
	}
}

func TestGoogleMonthlyReceiptSendsForInitialOrderAndWorkerRenewal(t *testing.T) {
	h := googleHarness(t)
	const address = "google-renewal-receipt@example.com"
	s, _ := h.signInOn(address, "android")
	const (
		initialOrder = "GPA.3333-0804"
		renewalOrder = "GPA.3333-0804..0"
	)
	token := playToken(804)
	end := h.clock.Now().Add(25 * time.Hour)
	h.playSubscription(s.userID, googleBase, token, end, func(p *googleplay.Subscription) {
		p.LineItems[0].LatestSuccessfulOrderID = initialOrder
	})
	mustStatus(t, h.postGoogle(s.access, googleBase, token), http.StatusOK, "")
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPMonthlyReceipt, 1)
	assertGoogleReceiptMessages(h, address, domain.TypeIAPMonthlyReceipt+" kk", 1)

	h.play.UpdateSubscription(token, func(p *googleplay.Subscription) {
		p.SubscriptionState = domain.GoogleSubActive
		p.LatestOrderID = renewalOrder
		p.LineItems[0].LatestSuccessfulOrderID = renewalOrder
		p.LineItems[0].ExpiryTime = end.Add(30 * 24 * time.Hour).Format(time.RFC3339)
	})
	h.clock.Advance(2 * time.Hour)
	h.pushClock.Advance(2 * time.Hour)
	h.iap.Tick(context.Background())
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPMonthlyReceipt, 2)
	assertGoogleReceiptMessages(h, address, domain.TypeIAPMonthlyReceipt+" kk", 2)

	s, _ = h.signInOn(address, "android")
	replay := h.postGoogle(s.access, googleBase, token)
	mustStatus(t, replay, http.StatusOK, "")
	if replay.str("status") != "already_granted" {
		t.Fatalf("replayed renewal = %s", replay.raw)
	}
	h.iap.Tick(context.Background())
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPMonthlyReceipt, 2)
	assertGoogleReceiptMessages(h, address, domain.TypeIAPMonthlyReceipt+" kk", 2)
}

func TestGoogleYearlyReceiptUsesAnnualTemplate(t *testing.T) {
	h := googleHarness(t)
	const productID = "kz.aireply.pro.yearly"
	h.exec(`UPDATE iap_products SET google_product_id=?, is_active=1, off_android=0 WHERE code='pro_yearly'`, productID)
	const address = "google-yearly-receipt@example.com"
	s, _ := h.signInOn(address, "android")
	h.setPreferredLanguage(s.access, "uz")
	token := playToken(805)
	h.playSubscription(s.userID, productID, token, h.clock.Now().AddDate(1, 0, 0), func(p *googleplay.Subscription) {
		p.LineItems[0].LatestSuccessfulOrderID = p.LatestOrderID
	})
	mustStatus(t, h.postGoogle(s.access, productID, token), http.StatusOK, "")
	h.tick()
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPYearlyReceipt, 1)
	assertGoogleReceiptCount(h, s.userID, domain.TypeIAPMonthlyReceipt, 0)
	assertGoogleReceiptMessages(h, address, domain.TypeIAPYearlyReceipt+" uz", 1)
}

func TestGoogleSubscriptionReceiptRequiresSuccessfulProductionOrderOutsideGrace(t *testing.T) {
	var trial, proration googleplay.SubscriptionLineItem
	if err := json.Unmarshal([]byte(`{"offerPhase":{"freeTrial":{}}}`), &trial); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"offerPhase":{"prorationPeriod":{}}}`), &proration); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		status int
		change func(*googleplay.Subscription)
	}{
		{"missing successful order ID", http.StatusOK, func(p *googleplay.Subscription) {
			p.LineItems[0].LatestSuccessfulOrderID = ""
		}},
		{"grace with successful order ID", http.StatusOK, func(p *googleplay.Subscription) {
			p.SubscriptionState = domain.GoogleSubGrace
		}},
		{"free trial with successful order ID", http.StatusOK, func(p *googleplay.Subscription) {
			p.LineItems[0].OfferPhase = trial.OfferPhase
		}},
		{"proration with successful order ID", http.StatusOK, func(p *googleplay.Subscription) {
			p.LineItems[0].OfferPhase = proration.OfferPhase
		}},
		{"license test", http.StatusOK, func(p *googleplay.Subscription) {
			p.TestPurchase = &googleplay.TestPurchase{}
		}},
		{"pending", http.StatusAccepted, func(p *googleplay.Subscription) {
			p.SubscriptionState = domain.GoogleSubPending
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := googleHarness(t, withEnv("GOOGLE_PLAY_ACCEPT_TEST", "true"))
			s, _ := h.signInOn("google-unconfirmed-receipt@example.com", "android")
			token := playToken(806)
			h.playSubscription(s.userID, googleBase, token, h.clock.Now().Add(30*24*time.Hour), func(p *googleplay.Subscription) {
				p.LineItems[0].LatestSuccessfulOrderID = p.LatestOrderID
				tc.change(p)
			})
			mustStatus(t, h.postGoogle(s.access, googleBase, token), tc.status, "")
			h.tick()
			assertGoogleReceiptCount(h, s.userID, domain.TypeIAPMonthlyReceipt, 0)
			if n := len(h.mail.messages()); n != 0 {
				t.Fatalf("unconfirmed or non-production order sent %d emails", n)
			}
		})
	}
}

func assertGoogleReceiptCount(h *harness, userID, kind string, want int) {
	h.t.Helper()
	if got := h.notices(userID, kind); got != want {
		h.t.Fatalf("%s notification count = %d, want %d", kind, got, want)
	}
	got := h.scalar(`SELECT COUNT(*) FROM notification_deliveries d JOIN notifications n ON n.id=d.notification_id
		WHERE n.user_id=? AND n.type=? AND d.channel='email' AND d.status='provider_accepted'`, userID, kind)
	if got != want {
		h.t.Fatalf("%s accepted email outbox count = %d, want %d", kind, got, want)
	}
}

func assertGoogleReceiptMessages(h *harness, address, subject string, want int) {
	h.t.Helper()
	messages := h.mail.messages()
	if len(messages) != want {
		h.t.Fatalf("sent email count = %d, want %d", len(messages), want)
	}
	keys := make(map[string]bool, want)
	for _, msg := range messages {
		if msg.To != address || msg.Content.Subject != subject {
			h.t.Fatalf("email recipient/subject = %q/%q, want %q/%q", msg.To, msg.Content.Subject, address, subject)
		}
		if msg.IdempotencyKey == "" || strings.Contains(msg.IdempotencyKey, "opaque-token-") || keys[msg.IdempotencyKey] {
			h.t.Fatalf("missing, unsafe or reused email idempotency key %q", msg.IdempotencyKey)
		}
		keys[msg.IdempotencyKey] = true
	}
}
