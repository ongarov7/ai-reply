package apptest

import (
	"context"
	"net/http"
	"testing"

	"github.com/aireply/ai-reply-back-end/internal/catalog"
	"github.com/aireply/ai-reply-back-end/internal/iap/appstore/appstoretest"
	"github.com/aireply/ai-reply-back-end/internal/iap/googleplay"
)

func TestPack30PublicationPreservesPaidRepliesAndUpdatesEveryStore(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, approvedEntitlements(), withIAP(t))
	prices := catalog.New(h.db)
	if err := prices.EnsureInitial(ctx); err != nil {
		t.Fatal(err)
	}
	const sku = "kz.aireply.pack30"
	publish := func(amount int64) {
		t.Helper()
		current, err := prices.Published(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i := range current.Products {
			p := &current.Products[i]
			if p.Code == "pack30" {
				p.PriceMinor, p.AppleProductID, p.GoogleProductID, p.AvailableAndroid = amount, sku, sku, true
			}
		}
		draft, err := prices.SaveDraft(ctx, "owner", 0, current.Products)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := prices.Publish(ctx, "owner", draft.ID, draft.Revision); err != nil {
			t.Fatal(err)
		}
	}
	publish(13000)
	mustStatus(t, h.adminCall(h.signInAdmin(), http.MethodPost, "/settings/iap", map[string]any{"enabled": true}), http.StatusOK, "")
	ios := h.signIn("pack30-ios@example.com")
	android, _ := h.signInOn("pack30-android@example.com", "android")
	old := h.appleTx(ios.userID, "old-pack30", sku, func(tx *appstoretest.Transaction) { tx.Price = 130000 })
	mustStatus(t, h.postApple(ios.access, old), http.StatusOK, "")
	publish(30000)

	web, _, err := prices.ProductForWeb(ctx, "pack30")
	if err != nil || web.PriceMinor != 30000 || web.Currency != "KZT" || web.Units != 30 {
		t.Fatalf("website pack: %+v, %v", web, err)
	}
	for platform, buyer := range map[string]session{"ios": ios, "android": android} {
		res := h.products(buyer.access, platform)
		mustStatus(t, res, http.StatusOK, "")
		var pack map[string]any
		for _, row := range res.body["products"].([]any) {
			if p := row.(map[string]any); p["code"] == "pack30" {
				pack = p
			}
		}
		if pack["price"] != float64(30000) || pack["currency"] != "KZT" || pack["store_product_id"] != sku ||
			pack["units"] != float64(30) || pack["credits_never_expire"] != true {
			t.Fatalf("%s pack: %v", platform, pack)
		}
	}
	mustStatus(t, h.postApple(ios.access, old), http.StatusOK, "")
	if n := h.scalar(`SELECT count(*) FROM iap_purchases WHERE transaction_id='old-pack30' AND price_milliunits=130000 AND currency='KZT'`); n != 1 {
		t.Fatal("the price change rewrote a paid receipt")
	}
	for i, region := range []struct {
		play, storefront, currency string
		milliunits                 int64
	}{
		{"KZ", "KAZ", "KZT", 300000},
		{"UZ", "UZB", "USD", 990},
		{"KG", "KGZ", "USD", 990},
	} {
		token := playToken(9100 + i)
		h.playPurchase(android.userID, sku, token, func(p *googleplay.ProductPurchase) { p.RegionCode = region.play })
		mustStatus(t, h.postGoogle(android.access, sku, token), http.StatusOK, "")
		mustStatus(t, h.postGoogle(android.access, sku, token), http.StatusOK, "")
		if got := h.creditsLeft(android.access); got != float64(30*(i+1)) {
			t.Fatalf("%s: expected one grant per Play purchase, got %v replies", region.play, got)
		}
		txID := "pack30-" + region.storefront
		signed := h.appleTx(ios.userID, txID, sku, func(tx *appstoretest.Transaction) {
			tx.Storefront, tx.Currency, tx.Price = region.storefront, region.currency, region.milliunits
		})
		mustStatus(t, h.postApple(ios.access, signed), http.StatusOK, "")
		mustStatus(t, h.postApple(ios.access, signed), http.StatusOK, "")
		if h.scalar(`SELECT count(*) FROM iap_purchases WHERE transaction_id=? AND price_milliunits=? AND currency=?`, txID, region.milliunits, region.currency) != 1 {
			t.Fatalf("%s: signed receipt amount changed", region.storefront)
		}
		if got := h.creditsLeft(ios.access); got != float64(30*(i+2)) {
			t.Fatalf("%s: expected the original pack and one grant per Apple purchase, got %v replies", region.storefront, got)
		}
	}
}
