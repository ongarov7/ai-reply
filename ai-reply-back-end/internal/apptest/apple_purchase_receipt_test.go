package apptest

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/email"
	"github.com/aireply/ai-reply-back-end/internal/iap/appstore"
	"github.com/aireply/ai-reply-back-end/internal/iap/appstore/appstoretest"
	"github.com/aireply/ai-reply-back-end/internal/localization"
)

func newAppleReceiptHarness(t *testing.T, opts ...harnessOption) *harness {
	t.Helper()
	h := newHarness(t, append([]harnessOption{withIAP(t), approvedEntitlements()}, opts...)...)
	h.enableApprovedProducts()
	bundle, err := localization.Load()
	if err != nil {
		t.Fatal(err)
	}
	h.notify.WithEmail(h.mail, email.NotificationTemplates{Translate: bundle.T, Brand: "Reply AI"})
	return h
}

func TestApplePackReceiptIsSentOnceAfterGrant(t *testing.T) {
	h := newAppleReceiptHarness(t)
	const address = "apple-pack-receipt@example.com"
	s := h.signIn(address)
	h.setPreferredLanguage(s.access, "en")
	signed := h.appleTx(s.userID, "receipt-pack", "test.pack30", nil)
	first := h.postApple(s.access, signed)
	mustStatus(t, first, http.StatusOK, "")
	if first.str("status") != "granted" || h.creditsLeft(s.access) != 30 {
		t.Fatalf("pack was not credited: %s", first.raw)
	}
	replay := h.postApple(s.access, signed)
	mustStatus(t, replay, http.StatusOK, "")
	if replay.str("status") != "already_granted" {
		t.Fatalf("purchase replay: %s", replay.raw)
	}
	if count := h.notices(s.userID, domain.TypeIAPPackReceipt); count != 1 {
		t.Fatalf("queued pack receipts = %d, want 1", count)
	}
	if count := len(h.mail.messages()); count != 0 {
		t.Fatalf("verification sent %d emails before the worker ran", count)
	}
	h.tick()
	h.tick()
	mails := h.mail.messages()
	if len(mails) != 1 {
		t.Fatalf("pack receipt emails = %d, want 1", len(mails))
	}
	msg := mails[0]
	if msg.To != address || msg.IdempotencyKey == "" || msg.Content.Subject != "Reply pack purchase confirmed" ||
		msg.Content.HTML == "" || !strings.Contains(msg.Content.Text, "30 replies") {
		t.Fatalf("pack receipt = %+v", msg)
	}
}

func TestAppleSubscriptionReceiptsAreSentOncePerPaidPeriod(t *testing.T) {
	for _, tc := range []struct {
		product, receiptType, subject string
		months                        int
		webhookFirst                  bool
	}{
		{"pro_monthly", domain.TypeIAPMonthlyReceipt, "Monthly subscription purchase confirmed", 1, false},
		{"pro_yearly", domain.TypeIAPYearlyReceipt, "Yearly subscription purchase confirmed", 12, true},
	} {
		t.Run(tc.product, func(t *testing.T) {
			h := newAppleReceiptHarness(t)
			const address = "apple-subscription-receipt@example.com"
			s := h.signIn(address)
			h.setPreferredLanguage(s.access, "en")
			start := h.clock.Now()
			end := start.AddDate(0, tc.months, 0)
			first := h.subscriptionTx(s.userID, "receipt-initial", "receipt-initial", tc.product, start, end, nil)
			if tc.webhookFirst {
				mustStatus(t, h.appleNotification(appstore.NotificationSubscribed, "receipt-subscribe", first), http.StatusOK, "")
				mustStatus(t, h.postApple(s.access, first), http.StatusOK, "")
			} else {
				mustStatus(t, h.postApple(s.access, first), http.StatusOK, "")
				mustStatus(t, h.appleNotification(appstore.NotificationSubscribed, "receipt-subscribe", first), http.StatusOK, "")
			}
			if count := h.notices(s.userID, tc.receiptType); count != 1 {
				t.Fatalf("queued initial receipts = %d, want 1", count)
			}
			h.tick()
			if count := len(h.mail.messages()); count != 1 {
				t.Fatalf("initial receipt emails = %d, want 1", count)
			}

			h.clock.Advance(end.Sub(start))
			h.pushClock.Advance(end.Sub(start))
			s = h.signIn(address)
			renewal := h.subscriptionTx(s.userID, "receipt-renewal", "receipt-initial", tc.product, end, end.AddDate(0, tc.months, 0),
				func(tx *appstoretest.Transaction) { tx.Price = 790_000 })
			mustStatus(t, h.appleNotification(appstore.NotificationRenewed, "receipt-renew", renewal), http.StatusOK, "")
			mustStatus(t, h.appleNotification(appstore.NotificationRenewed, "receipt-renew", renewal), http.StatusOK, "")
			mustStatus(t, h.appleNotification(appstore.NotificationRenewed, "receipt-renew-again", renewal), http.StatusOK, "")
			mustStatus(t, h.postApple(s.access, renewal), http.StatusOK, "")
			h.tick()
			mustStatus(t, h.postApple(s.access, first), http.StatusOK, "")
			h.tick()

			mails := h.mail.messages()
			if len(mails) != 2 {
				t.Fatalf("subscription receipt emails = %d, want 2", len(mails))
			}
			if mails[0].To != address || mails[1].To != address || mails[0].IdempotencyKey == "" || mails[1].IdempotencyKey == "" ||
				mails[0].IdempotencyKey == mails[1].IdempotencyKey || mails[0].Content.Subject != tc.subject || mails[1].Content.Subject != tc.subject {
				t.Fatalf("subscription receipts did not represent two distinct charges: %+v", mails)
			}
		})
	}
}

func TestAppleReceiptSkipsPackRefundedBeforeDispatch(t *testing.T) {
	h := newAppleReceiptHarness(t)
	s := h.signIn("apple-refunded-receipt@example.com")
	const transactionID = "receipt-refunded-before-dispatch"
	purchasedAt := h.clock.Now()
	paid := h.appleTx(s.userID, transactionID, "test.pack30", nil)
	mustStatus(t, h.postApple(s.access, paid), http.StatusOK, "")
	if count := h.notices(s.userID, domain.TypeIAPPackReceipt); count != 1 {
		t.Fatalf("queued pack receipts = %d, want 1", count)
	}
	h.clock.Advance(time.Minute)
	h.pushClock.Advance(time.Minute)
	refunded := h.appleTx(s.userID, transactionID, "test.pack30", func(tx *appstoretest.Transaction) {
		tx.PurchaseDate = purchasedAt.UnixMilli()
		tx.RevocationDate = h.clock.Now().UnixMilli()
	})
	mustStatus(t, h.appleNotification(appstore.NotificationRefund, "receipt-refunded-before-dispatch-event", refunded), http.StatusOK, "")
	if h.creditsLeft(s.access) != 0 {
		t.Fatal("refund fixture did not revoke the pack")
	}
	h.tick()
	if count := len(h.mail.messages()); count != 0 {
		t.Fatalf("refunded pack reached the mailer %d times", count)
	}
}

func TestAppleReceiptExcludesSandboxMacAndNonChargeEvents(t *testing.T) {
	const address = "apple-non-receipts@example.com"
	const macBundle = "kz.ai-reply.desktop"
	h := newAppleReceiptHarness(t, withEnv("APPLE_IAP_MACOS_BUNDLE_ID", macBundle), withEnv("APPLE_IAP_SANDBOX_ACCOUNTS", address))
	s := h.signIn(address)
	start := h.clock.Now()
	end := start.AddDate(0, 1, 0)

	sandboxPack := h.appleTx(s.userID, "receipt-sandbox", "test.pack30",
		func(tx *appstoretest.Transaction) { tx.Environment = appstore.EnvironmentSandbox })
	mustStatus(t, h.postApple(s.access, sandboxPack), http.StatusOK, "")
	if h.creditsLeft(s.access) != 30 {
		t.Fatal("sandbox fixture was not granted to the review account")
	}
	mac := h.subscriptionTx(s.userID, "receipt-mac", "receipt-mac", "pro_monthly", start, end,
		func(tx *appstoretest.Transaction) { tx.BundleID = macBundle })
	mustStatus(t, h.postApple(s.access, mac), http.StatusOK, "")
	free := h.subscriptionTx(s.userID, "receipt-free", "receipt-free", "pro_monthly", start, end,
		func(tx *appstoretest.Transaction) { tx.Price = 0 })
	mustStatus(t, h.postApple(s.access, free), http.StatusOK, "")
	refund := h.subscriptionTx(s.userID, "receipt-refund", "receipt-refund", "pro_monthly", start, end,
		func(tx *appstoretest.Transaction) { tx.RevocationDate = start.UnixMilli() })
	mustStatus(t, h.appleNotification(appstore.NotificationRefund, "receipt-refund-event", refund), http.StatusOK, "")
	oldStart, oldEnd := start.AddDate(0, -2, 0), start.AddDate(0, -1, 0)
	expired := h.subscriptionTx(s.userID, "receipt-expired", "receipt-expired", "pro_monthly", oldStart, oldEnd, nil)
	mustStatus(t, h.appleNotification(appstore.NotificationExpired, "receipt-expired-event", expired), http.StatusOK, "")
	historical := h.subscriptionTx(s.userID, "receipt-historical", "receipt-historical", "pro_monthly", oldStart, oldEnd, nil)
	mustStatus(t, h.postApple(s.access, historical), http.StatusOK, "")
	failed := h.subscriptionTx(s.userID, "receipt-failed", "receipt-failed", "pro_monthly", oldStart, oldEnd, nil)
	mustStatus(t, h.appleNotification(appstore.NotificationFailedRenewal, "receipt-failed-event", failed), http.StatusOK, "")

	for _, kind := range []string{domain.TypeIAPPackReceipt, domain.TypeIAPMonthlyReceipt, domain.TypeIAPYearlyReceipt} {
		if count := h.notices(s.userID, kind); count != 0 {
			t.Errorf("queued %s notifications = %d, want 0", kind, count)
		}
	}
	h.tick()
	if count := len(h.mail.messages()); count != 0 {
		t.Fatalf("emails for excluded purchases = %d, want 0", count)
	}
}
