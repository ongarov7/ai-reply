package adminapi

import (
	"context"
	"errors"

	"github.com/aireply/ai-reply-back-end/internal/catalog"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/iap"
)

type offerPrice struct {
	Platform        string `json:"platform"`
	PriceMinor      int64  `json:"price_minor"`
	Currency        string `json:"currency"`
	BillingPeriod   string `json:"billing_period"`
	StorePriceMinor int64  `json:"store_price_minor,omitempty"`
}

func (s *Server) currentOfferPrices(ctx context.Context) (map[string][]offerPrice, error) {
	if s.catalog == nil {
		return nil, nil
	}
	published, err := s.catalog.Published(ctx)
	if err != nil {
		return nil, err
	}
	return s.publishedOfferPrices(ctx, published)
}

func (s *Server) publishedOfferPrices(ctx context.Context, published catalog.Version) (map[string][]offerPrice, error) {
	prices := make(map[string][]offerPrice, len(published.Products))
	active := make(map[string]bool, len(published.Products))
	for _, p := range published.Products {
		// Empty prices distinguish retired catalog entries from older custom products.
		prices[p.Code] = []offerPrice{}
		active[p.Code] = p.Active
	}
	if s.iap != nil {
		for _, platform := range []string{domain.PlatformIOS, domain.PlatformAndroid} {
			products, err := s.iap.Products(ctx, platform)
			if errors.Is(err, domain.ErrIAPUnavailable) {
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, product := range products {
				if enabled, managed := active[product.Code]; managed && !enabled {
					continue
				}
				var plan domain.Plan
				if product.Kind == domain.ProductSubscription {
					plan, err = s.admin.Plan(ctx, product.PlanID)
					if err != nil {
						return nil, err
					}
				}
				price, currency := iap.ConfiguredPrice(s.cfg.IAP, product, plan, platform)
				if price > 0 && currency != "" {
					offer := offerPrice{Platform: platform, PriceMinor: price, Currency: currency, BillingPeriod: product.BillingPeriod}
					prices[product.Code] = append(prices[product.Code], withIOSReferencePrice(offer, product, plan))
				}
			}
		}
	}
	for _, p := range published.Products {
		if p.Active && p.AvailableWeb && p.PriceMinor > 0 {
			prices[p.Code] = append(prices[p.Code], offerPrice{Platform: domain.PlatformWeb, PriceMinor: p.PriceMinor, Currency: p.Currency, BillingPeriod: p.BillingPeriod})
		}
	}
	return prices, nil
}

func withIOSReferencePrice(offer offerPrice, product domain.IAPProduct, plan domain.Plan) offerPrice {
	const referencePrice = 99000 // 990 KZT, dashboard only.
	const priceRequiringReview = 999000
	if offer.Platform == domain.PlatformIOS && offer.Currency == "KZT" &&
		product.Code == "pro_monthly" && product.Kind == domain.ProductSubscription &&
		product.BillingPeriod == "month" && product.AppleProductID == "kz.aireply.pro.monthly" &&
		plan.Code == "pro_monthly" && plan.Unlimited() &&
		offer.PriceMinor != referencePrice && offer.PriceMinor != priceRequiringReview {
		offer.StorePriceMinor, offer.PriceMinor = offer.PriceMinor, referencePrice
	}
	return offer
}
