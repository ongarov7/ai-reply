package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/alerts"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/repository"
)

func TestBillingAdminDisplaysCurrentOffersAndKeepsPurchaseAmounts(t *testing.T) {
	type price struct {
		Platform        string `json:"platform"`
		PriceMinor      int64  `json:"price_minor"`
		StorePriceMinor int64  `json:"store_price_minor"`
		BillingPeriod   string `json:"billing_period"`
	}
	for _, tc := range []struct {
		name       string
		configured int64
		display    int64
		disclosed  int64
	}{
		{"requested reference", 99900, 99000, 99900},
		{"9,990 requires review", 999000, 999000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := billingPrimaryFixture(t)
			cfg.IAP.AppleEnabled = true
			cfg.IAP.AppleProMonthlyKZTPriceMinor = tc.configured
			cfg.IAP.AppleProYearlyKZTPriceMinor = 1199000
			ctx, cancel := context.WithCancel(context.Background())
			var workers sync.WaitGroup
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			app, err := buildApplication(ctx, cfg, log, alerts.New(alerts.Config{}, nil), &workers)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			t.Cleanup(func() {
				cancel()
				workers.Wait()
				app.close()
			})

			db := billingOpenFixtureDB(t, cfg.Database.Path)
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Writer().ExecContext(ctx, query, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(`UPDATE system_settings SET value='true' WHERE key='iap_enabled'`)
			exec(`UPDATE iap_products SET apple_product_id='kz.aireply.pro.monthly',is_active=1,off_ios=0 WHERE code='pro_monthly'`)
			exec(`UPDATE iap_products SET apple_product_id='kz.aireply.pro.yearly',is_active=1,off_ios=0 WHERE code='pro_yearly'`)
			exec(`UPDATE iap_products SET is_active=1,off_ios=0 WHERE code='pack500'`)
			repo := repository.New(db)
			user, err := repo.CreateUser(ctx, domain.User{ID: "historical-buyer", Email: "billing-history@example.invalid", Status: domain.UserActive})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			if _, err := repo.InsertCreditGrant(ctx, domain.CreditGrant{UserID: user.ID, Kind: domain.GrantPack, UnitsTotal: 20, UnitsRemaining: 20}, now); err != nil {
				t.Fatal(err)
			}
			exec(`INSERT INTO iap_purchases(id,user_id,provider,environment,store_product_id,product_code,transaction_id,status,purchased_at,created_at,updated_at,price_milliunits,currency)
				VALUES('receipt',?,'app_store','Production','kz.aireply.pro.monthly','pro_monthly','transaction','granted',?,?,?,3990000,'KZT')`,
				user.ID, now.UnixMilli(), now.UnixMilli(), now.UnixMilli())

			cookie := billingAdminLogin(t, app.handler, cfg, "")
			for _, path := range []string{"/billing/catalog", "/plans", "/iap/products", "/dashboard?range=30d"} {
				response := billingRequest(app.handler, http.MethodGet, "/api/v1/admin"+path, "", "", cookie)
				var got struct {
					OfferPrices       map[string][]price `json:"offer_prices"`
					PurchaseBreakdown []struct {
						Code    string                      `json:"product_code"`
						Amounts []repository.PurchaseAmount `json:"amounts"`
					} `json:"purchase_breakdown"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &got); response.Code != http.StatusOK || err != nil {
					t.Fatalf("%s: %d %v", path, response.Code, err)
				}
				monthly := got.OfferPrices["pro_monthly"]
				if len(monthly) != 2 ||
					monthly[0] != (price{domain.PlatformIOS, tc.display, tc.disclosed, "month"}) ||
					monthly[1] != (price{domain.PlatformWeb, 399000, 0, "month"}) {
					t.Fatalf("%s monthly offers: %+v", path, monthly)
				}
				if yearly := got.OfferPrices["pro_yearly"]; len(yearly) != 2 || yearly[0].PriceMinor != 1199000 || yearly[1].PriceMinor != 3999000 {
					t.Fatalf("%s yearly offers: %+v", path, yearly)
				}
				if len(got.OfferPrices["base_monthly"]) != 0 || len(got.OfferPrices["base_yearly"]) != 0 {
					t.Fatalf("%s retired Base reappeared", path)
				}
				if pack := got.OfferPrices["pack500"]; len(pack) != 1 || pack[0] != (price{domain.PlatformWeb, 99000, 0, ""}) {
					t.Fatalf("%s retired native pack offers: %+v", path, pack)
				}
				if path == "/dashboard?range=30d" {
					rows := got.PurchaseBreakdown
					if len(rows) != 1 || rows[0].Code != "pro_monthly" || len(rows[0].Amounts) != 1 || rows[0].Amounts[0].AmountMilliunits != 3990000 {
						t.Fatalf("historical money changed: %+v", rows)
					}
				}
			}
			balance, err := repo.CreditBalance(ctx, user.ID, now)
			if err != nil || balance.Packs != 20 {
				t.Fatalf("purchased credit balance changed: %+v %v", balance, err)
			}
		})
	}
}
