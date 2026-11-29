package ai

import (
	"context"
	"errors"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// A platform mismatch or occupied slot can fall back to purchased replies.
// Revoked devices, inconsistent identities and storage failures stay denied.
func purchasedDeviceFallback(ent domain.Entitlement, err error) bool {
	return ent.Unlimited && (errors.Is(err, domain.ErrProDeviceLimit) ||
		errors.Is(err, domain.ErrProPlatformMismatch))
}

func standardPackPricing(reason error) bool {
	return errors.Is(reason, domain.ErrProPlatformMismatch) || errors.Is(reason, domain.ErrProStoreDeviceLimit)
}

// This is request-scoped accounting, not a change to the paid subscription.
// The repository independently restricts the reservation and its replay to
// purchased packs; neither a plan allowance nor bonuses can pay for this call.
func purchasedOnlyEntitlement(ent domain.Entitlement) domain.Entitlement {
	ent.Unlimited = false
	ent.DailyLimit, ent.MonthlyLimit, ent.DailyCreditGrant = 0, 0, 0
	ent.CreditsNeverExpire = false
	ent.Balance = domain.CreditBalance{Packs: ent.Balance.Packs}
	return ent
}

func (s *Service) generationEntitlement(ctx context.Context, user domain.User, deviceID string) (domain.Entitlement, error, error) {
	ent, err := s.subs.Entitlement(ctx, user.ID)
	if err != nil {
		return domain.Entitlement{}, nil, err
	}
	if s.proDevices == nil {
		return ent, nil, nil
	}
	if err := s.proDevices.Authorize(ctx, user, deviceID, ent); err != nil {
		if !purchasedDeviceFallback(ent, err) {
			return domain.Entitlement{}, nil, err
		}
		return purchasedOnlyEntitlement(ent), err, nil
	}
	return ent, nil, nil
}
