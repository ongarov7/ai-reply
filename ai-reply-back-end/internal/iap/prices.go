package iap

import (
	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// ConfiguredPrice is the catalogue price sent to clients. Store receipts and
// checkout prices come from the store itself.
func ConfiguredPrice(cfg config.IAP, product domain.IAPProduct, plan domain.Plan, platform string) (int64, string) {
	price, currency := product.PriceMinor, product.Currency
	if product.Kind != domain.ProductSubscription {
		return price, currency
	}
	if currency == "" {
		price, currency = plan.Price, plan.Currency
	}
	if currency != "KZT" {
		return price, currency
	}
	switch {
	case product.Code == "pro_monthly" && product.BillingPeriod == "month" &&
		product.StoreID(platform) == "kz.aireply.pro.monthly":
		if platform == domain.PlatformIOS && cfg.AppleProMonthlyKZTPriceMinor > 0 {
			return cfg.AppleProMonthlyKZTPriceMinor, currency
		}
		if platform == domain.PlatformAndroid && cfg.GoogleProMonthlyKZTPriceMinor > 0 &&
			plan.Code == "pro_monthly" && plan.Unlimited() {
			return cfg.GoogleProMonthlyKZTPriceMinor, currency
		}
	case product.Code == "pro_yearly" && product.BillingPeriod == "year" &&
		product.StoreID(platform) == "kz.aireply.pro.yearly" && plan.Code == "pro_yearly" && plan.Unlimited():
		if platform == domain.PlatformIOS && cfg.AppleProYearlyKZTPriceMinor > 0 {
			return cfg.AppleProYearlyKZTPriceMinor, currency
		}
		if platform == domain.PlatformAndroid && cfg.GoogleProYearlyKZTPriceMinor > 0 {
			return cfg.GoogleProYearlyKZTPriceMinor, currency
		}
	}
	return price, currency
}
