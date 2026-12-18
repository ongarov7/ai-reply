package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

// queueIAPReceipt records an email in the same transaction as the verified grant.
// The dispatcher reads the account's verified address when it sends the email.
func queueIAPReceipt(ctx context.Context, tx *sql.Tx, p domain.IAPPurchase, now time.Time) error {
	if p.Status != domain.PurchaseGranted || p.Environment != domain.EnvironmentProduction {
		return nil
	}
	order := p.TransactionID
	if p.Provider == domain.ProviderGooglePlay {
		order = p.OrderID
	}
	if order == "" {
		return nil
	}

	product, err := iapProductByStoreID(ctx, tx, p.Provider, p.StoreProductID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var kind string
	switch {
	case product.Kind == domain.ProductPack:
		kind = domain.TypeIAPPackReceipt
	case product.Kind == domain.ProductSubscription && product.BillingPeriod == "month":
		kind = domain.TypeIAPMonthlyReceipt
	case product.Kind == domain.ProductSubscription && product.BillingPeriod == "year":
		kind = domain.TypeIAPYearlyReceipt
	default:
		return nil
	}

	var preferred, accountLocale string
	err = tx.QueryRowContext(ctx, `SELECT preferred_language, locale FROM users
		WHERE id=? AND kind='account' AND status=? AND deleted_at IS NULL`, p.UserID, domain.UserActive).Scan(&preferred, &accountLocale)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	deviceLocale, err := latestInstallationLocale(ctx, tx, p.UserID)
	if err != nil {
		return err
	}
	locale := domain.ResolveLanguage(preferred, deviceLocale, accountLocale)
	name := product.LocalizedName(locale)
	params := map[string]string{"product": name, "purchase_id": p.ID}
	if kind == domain.TypeIAPPackReceipt {
		params["units"] = strconv.Itoa(p.Units)
	}

	id := traits.NewID()
	key := fmt.Sprintf("iap_receipt:%s:%x", p.Provider, sha256.Sum256([]byte(order)))
	createdAt := ms(now)
	res, err := tx.ExecContext(ctx, insertNotification, id, UserNotificationKey(p.UserID, key), key, nil, p.UserID,
		domain.CategorySubscription, kind, locale, name, "", "", "{}", encodeData(params), createdAt)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	return insertOwnDelivery(ctx, tx, id, p.UserID, domain.ChannelEmail, domain.ProviderEmail, "", createdAt)
}

// IAPReceiptStillGranted detects a refund or revocation recorded before dispatch.
func (s *Store) IAPReceiptStillGranted(ctx context.Context, userID, purchaseID string) (bool, error) {
	var usable bool
	err := s.db.Reader().QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM iap_purchases WHERE id=? AND user_id=? AND status=?
	)`, purchaseID, userID, domain.PurchaseGranted).Scan(&usable)
	return usable, err
}
