package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// With unlimited access scoped to its purchase platform, an App Store iOS Pro
// does not cover a computer: the account page keeps website Pro on sale and
// the checkout accepts it. An unidentified historical App Store record keeps
// the account-wide policy, so for it website Pro stays a duplicate.
func TestWebsiteSellsComputerProNextToPhoneOnlyStorePro(t *testing.T) {
	cfg := webTestConfig(t)
	cfg.BCCCheckout.RecurringEnabled = true
	cfg.ProDevices.Enabled, cfg.ProDevices.ShadowMode, cfg.ProDevices.ClientsReady = true, false, true
	cfg.ProDevices.LegacySessions, cfg.ProDevices.StorePlatformScope = true, true
	app := webTestApplication(t, cfg)
	db := billingOpenFixtureDB(t, cfg.Database.Path)
	cookie, snapshot := webTestSignIn(t, app.handler, "", "phone-pro-buys-computer@example.com")
	now := time.Now()
	if _, err := db.Writer().Exec(`INSERT INTO apple_subscriptions(original_transaction_id,user_id,transaction_id,product_id,plan_id,environment,purchased_at,expires_at,signed_at,revoked_at,auto_renew,updated_at,platform)
 SELECT 'phone-pro-root',?,'phone-pro-tx','kz.aireply.pro.monthly',id,'Production',?,?,?,NULL,1,?,'ios' FROM plans WHERE code='pro_monthly'`,
		snapshot.User.ID, now.Add(-time.Hour).UnixMilli(), now.Add(30*24*time.Hour).UnixMilli(), now.UnixMilli(), now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	session := func() map[string]any {
		t.Helper()
		w := webTestRequest(app.handler, http.MethodGet, "/account/api/session", nil, cookie, "", "")
		if w.Code != http.StatusOK {
			t.Fatalf("session: %d %s", w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	checkout := func(key string) *responseLike {
		t.Helper()
		view := session()
		bank, _ := view["bank"].(map[string]any)
		var price float64
		products, _ := bank["products"].([]any)
		for _, raw := range products {
			if p, _ := raw.(map[string]any); p["code"] == "pro_monthly" {
				price, _ = p["price_minor"].(float64)
			}
		}
		if price == 0 {
			t.Fatalf("website Pro is not on sale: %v", bank)
		}
		body := map[string]any{"product_code": "pro_monthly", "expected_user_id": snapshot.User.ID,
			"expected_catalog_version": snapshot.Bank.Version, "expected_price_minor": int64(price), "expected_units": 0,
			"terms_version": snapshot.Bank.Terms, "accept_terms": true, "accept_recurring": true,
			"recurring_terms_version": "2026-11-01", "recurring_until": now.AddDate(2, 0, 0).Format("20060102")}
		w := webTestRequest(app.handler, http.MethodPost, "/account/api/checkout", body, cookie, "https://billing.example.invalid", key)
		return &responseLike{code: w.Code, body: w.Body.String()}
	}

	view := session()
	usage, _ := view["usage"].(map[string]any)
	bank, _ := view["bank"].(map[string]any)
	if usage["unlimited"] != true || bank["unlimited_active"] != false {
		t.Fatalf("an iOS-only Pro must leave website Pro on sale: usage=%v bank.unlimited_active=%v", usage["unlimited"], bank["unlimited_active"])
	}
	if res := checkout("computer-pro-0001"); res.code != http.StatusCreated {
		t.Fatalf("website Pro next to iOS Pro was refused: %d %s", res.code, res.body)
	}

	if _, err := db.Writer().Exec(`UPDATE apple_subscriptions SET platform='' WHERE original_transaction_id='phone-pro-root'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Writer().Exec(`UPDATE bcc_subscriptions SET status='expired' WHERE user_id=?`, snapshot.User.ID); err != nil {
		t.Fatal(err)
	}
	if bank, _ := session()["bank"].(map[string]any); bank["unlimited_active"] != true {
		t.Fatalf("an unidentified App Store Pro still covers a computer: %v", bank["unlimited_active"])
	}
	if res := checkout("computer-pro-0002"); res.code != http.StatusConflict || !strings.Contains(res.body, "unlimited_active") {
		t.Fatalf("a duplicate website Pro was accepted: %d %s", res.code, res.body)
	}
}

type responseLike struct {
	code int
	body string
}
