// Package subscriptions — жазылым және қолданушының нақты құқығы (entitlement).
package subscriptions

import (
	"context"
	"errors"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/plans"
	"github.com/aireply/ai-reply-back-end/internal/repository"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

// Service — жазылымдар.
type Service struct {
	repo  *repository.Store
	plans *plans.Service
	loc   *time.Location
	clock traits.Clock
}

// New — қызмет. loc — күндік квота қайта жаңаратын белдеу.
func New(repo *repository.Store, planSvc *plans.Service, loc *time.Location) *Service {
	return &Service{repo: repo, plans: planSvc, loc: loc, clock: traits.SystemClock{}}
}

// WithClock — тестке арналған.
func (s *Service) WithClock(c traits.Clock) *Service { s.clock = c; return s }

// EnsureSubscription — жаңа қолданушыға тегін тариф береді.
func (s *Service) EnsureSubscription(ctx context.Context, userID string) error {
	if _, err := s.repo.CurrentSubscription(ctx, userID); err == nil {
		return nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	plan, err := s.plans.Default(ctx)
	if err != nil {
		return err
	}
	_, err = s.repo.CreateSubscription(ctx, domain.Subscription{
		UserID:    userID,
		PlanID:    plan.ID,
		Status:    domain.SubActive,
		Source:    "system",
		StartedAt: s.clock.Now(),
	})
	return err
}

// Current — ағымдағы жазылым (болмаса — ErrNotFound).
func (s *Service) Current(ctx context.Context, userID string) (domain.Subscription, error) {
	return s.repo.CurrentSubscription(ctx, userID)
}

// History — жазылым тарихы.
func (s *Service) History(ctx context.Context, userID string) ([]domain.Subscription, error) {
	return s.repo.SubscriptionsByUser(ctx, userID)
}

// Assign — тарифті ауыстыру (әкімші не төлем нәтижесі).
func (s *Service) Assign(ctx context.Context, userID, planID, source string, expires *time.Time) (domain.Subscription, error) {
	plan, err := s.repo.Plan(ctx, planID)
	if err != nil {
		return domain.Subscription{}, err
	}
	now := s.clock.Now()
	return s.repo.ReplaceSubscription(ctx, userID, domain.Subscription{
		UserID:    userID,
		PlanID:    plan.ID,
		Status:    domain.SubActive,
		Source:    source,
		StartedAt: now,
		ExpiresAt: periodEnd(plan, now, expires),
	})
}

// AssignForPayment — төлемді аяқтап, оның тарифін береді (бір транзакция, Assign сияқты кезең).
//
// applied=false: the payment had already been completed and nothing changed.
func (s *Service) AssignForPayment(ctx context.Context, userID, paymentID, planID, ref string) (domain.Subscription, bool, error) {
	plan, err := s.repo.Plan(ctx, planID)
	if err != nil {
		return domain.Subscription{}, false, err
	}
	now := s.clock.Now()
	applied, sub, err := s.repo.CompletePayment(ctx, paymentID, ref, domain.Subscription{
		UserID:    userID,
		PlanID:    plan.ID,
		Status:    domain.SubActive,
		Source:    "payment",
		StartedAt: now,
		ExpiresAt: periodEnd(plan, now, nil),
	})
	return sub, applied, err
}

// Renew — ағымдағы жарамды жазылым дәл осы тариф болса, тек мерзімін ауыстырады.
//
// true means it did: the person keeps the one subscription they have (and
// gets no second "plan active" notice). false means the current plan is a
// different one, or no longer usable, and the caller should Assign instead.
// The end date follows the same rule as Assign: without one, a paid plan
// with a period runs one period from now.
func (s *Service) Renew(ctx context.Context, userID, planID string, expires *time.Time) (bool, error) {
	current, err := s.repo.CurrentSubscription(ctx, userID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.clock.Now()
	if current.PlanID != planID || !current.IsUsable(now) {
		return false, nil
	}
	plan, err := s.repo.Plan(ctx, planID)
	if err != nil {
		return false, err
	}
	return true, s.SetExpiry(ctx, current.ID, userID, periodEnd(plan, now, expires))
}

// periodEnd — берілген мерзім, болмаса ақылы кезеңді тарифке бүгіннен бастап бір кезең.
func periodEnd(plan domain.Plan, now time.Time, expires *time.Time) *time.Time {
	if expires == nil && !plan.IsFree && plan.PeriodDays > 0 {
		end := now.AddDate(0, 0, plan.PeriodDays)
		return &end
	}
	return expires
}

// SetExpiry — мерзімді өзгерту.
func (s *Service) SetExpiry(ctx context.Context, subscriptionID, userID string, expires *time.Time) error {
	sub, err := s.repo.CurrentSubscription(ctx, userID)
	if err != nil {
		return err
	}
	if subscriptionID != "" && sub.ID != subscriptionID {
		return domain.ErrNotFound
	}
	sub.ExpiresAt = expires
	if expires != nil && expires.Before(s.clock.Now()) {
		sub.Status = domain.SubExpired
	} else if sub.Status == domain.SubExpired {
		sub.Status = domain.SubActive
	}
	return s.repo.UpdateSubscription(ctx, sub)
}

// Cancel — жазылымды тоқтату.
func (s *Service) Cancel(ctx context.Context, userID string) error {
	sub, err := s.repo.CurrentSubscription(ctx, userID)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	sub.Status = domain.SubCancelled
	sub.CancelledAt = &now
	return s.repo.UpdateSubscription(ctx, sub)
}

// ExpireDue — мерзімі өткендерін белгілеу (фон тапсырмасы).
func (s *Service) ExpireDue(ctx context.Context) (int64, error) {
	return s.repo.ExpireDueSubscriptions(ctx, s.clock.Now())
}

// Entitlement — қолданушының дәл қазіргі лимиттері мен қолданысы.
//
// Жазылым мерзімі өткен болса, қолданушы қызметсіз қалмайды: тегін тарифке
// түседі. Клиенттің «мен неше рет қолдандым» деген сөзіне ешқашан сенбейміз.
func (s *Service) Entitlement(ctx context.Context, userID string) (domain.Entitlement, error) {
	now := s.clock.Now()
	dailyCredits, hasAppleBase, err := s.repo.AccrueAppleBaseCredits(ctx, userID, now, s.loc)
	if err != nil {
		return domain.Entitlement{}, err
	}
	var (
		plan              domain.Plan
		sub               *domain.Subscription
		storeUnlimited    []domain.StoreUnlimitedAccess
		unscopedUnlimited bool
	)

	current, err := s.repo.CurrentSubscription(ctx, userID)
	switch {
	case err == nil:
		if current.IsUsable(now) {
			if p, err := s.repo.Plan(ctx, current.PlanID); err == nil {
				plan, sub = p, &current
				unscopedUnlimited = p.Unlimited()
			}
		}
	case !errors.Is(err, domain.ErrNotFound):
		return domain.Entitlement{}, err
	}

	if plan.ID == "" {
		free, err := s.plans.Default(ctx)
		if err != nil {
			return domain.Entitlement{}, err
		}
		plan = free
	}
	apple, err := s.repo.ActiveAppleSubscription(ctx, userID, now)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.Entitlement{}, err
	}
	if err == nil {
		applePlan, err := s.repo.Plan(ctx, apple.PlanID)
		if err != nil {
			return domain.Entitlement{}, err
		}
		if plan.IsFree || applePlan.Unlimited() || (!plan.Unlimited() && applePlan.DailyLimit >= plan.DailyLimit) {
			plan, sub = applePlan, &apple
		}
		if applePlan.Unlimited() {
			storeUnlimited, err = s.repo.ActiveAppleUnlimitedAccess(ctx, userID, now)
			if err != nil {
				return domain.Entitlement{}, err
			}
		}
	}

	google, err := s.repo.ActiveGoogleSubscription(ctx, userID, now)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.Entitlement{}, err
	}
	if err == nil {
		googlePlan, err := s.repo.Plan(ctx, google.PlanID)
		if err != nil {
			return domain.Entitlement{}, err
		}
		if plan.IsFree || googlePlan.Unlimited() || (!plan.Unlimited() && googlePlan.DailyLimit >= plan.DailyLimit) {
			plan, sub = googlePlan, &google
		}
		if googlePlan.Unlimited() {
			storeUnlimited = append(storeUnlimited, domain.StoreUnlimitedAccess{Platform: domain.PlatformAndroid, SubscriptionID: google.ID})
		}
	}

	bank, bankErr := s.repo.ActiveBankSubscription(ctx, userID, now)
	if bankErr != nil && !errors.Is(bankErr, domain.ErrNotFound) {
		return domain.Entitlement{}, bankErr
	}
	if bankErr == nil {
		bankPlan, err := s.repo.BankSubscriptionPlan(ctx, bank.ID, bank.PlanID)
		if err != nil {
			return domain.Entitlement{}, err
		}
		if plan.IsFree || bankPlan.Unlimited() || (!plan.Unlimited() && bankPlan.DailyLimit >= plan.DailyLimit) {
			plan, sub = bankPlan, &bank
		}
		if bankPlan.Unlimited() {
			// Website Pro is sold for a computer: with platform scoping it
			// belongs to one macOS or Windows registration, never a phone.
			storeUnlimited = append(storeUnlimited, domain.StoreUnlimitedAccess{Platform: domain.PlatformWeb, SubscriptionID: bank.ID})
		}
	}
	date, month := s.Keys(now)
	usedDay, usedMonth, err := s.repo.Counters(ctx, userID, date, month)
	if err != nil {
		return domain.Entitlement{}, err
	}
	// Pass, бонус және кредиттер — тарифтің үстінен (usage.welcome, credits, pass).
	balance, err := s.repo.CreditBalance(ctx, userID, now)
	if err != nil {
		return domain.Entitlement{}, err
	}

	dailyLimit, monthlyLimit := plan.DailyLimit, plan.MonthlyLimit
	if sub != nil && sub.Source == domain.ProviderAppStore && (plan.Code == "base_monthly" || plan.Code == "base_yearly") {
		dailyLimit, monthlyLimit = 0, 0
	} else if sub != nil && (sub.Source == "bcc" || sub.Source == domain.ProviderGooglePlay) && plan.EntitlementKind == domain.EntitlementMonthly {
		// The paid billing period already granted permanent credits. It does
		// not also create a resetting calendar-month quota.
		dailyLimit, monthlyLimit = 0, 0
	} else if sub != nil && plan.Code == "base_monthly" && plan.EntitlementKind == domain.EntitlementMonthly {
		// Existing manually assigned Base access keeps its daily allowance.
		dailyLimit, err = s.repo.LegacyBaseDailyUnits(ctx)
		if err != nil {
			return domain.Entitlement{}, err
		}
		monthlyLimit = 0
	}
	return domain.Entitlement{
		Plan:               plan,
		Subscription:       sub,
		DailyLimit:         dailyLimit,
		MonthlyLimit:       monthlyLimit,
		DailyCreditGrant:   dailyCredits,
		CreditsNeverExpire: hasAppleBase,
		Unlimited:          plan.Unlimited(),
		UsedToday:          usedDay,
		UsedMonth:          usedMonth,
		ResetsAt:           s.NextReset(now),
		Balance:            balance,
		StoreUnlimited:     storeUnlimited,
		UnscopedUnlimited:  unscopedUnlimited,
	}, nil
}

// Keys — квота кілттері: күн (YYYY-MM-DD) және ай (YYYY-MM) сервер белдеуінде.
//
// The reset boundary is the server's configured timezone, never the device
// clock: a phone with the wrong date cannot buy itself extra generations.
func (s *Service) Keys(now time.Time) (date string, month string) {
	local := now.In(s.loc)
	return local.Format("2006-01-02"), local.Format("2006-01")
}

// NextReset — келесі қайта жаңару сәті (жергілікті түн ортасы).
func (s *Service) NextReset(now time.Time) time.Time {
	local := now.In(s.loc)
	next := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.loc).AddDate(0, 0, 1)
	return next.UTC()
}

// Now — қызметтің уақыты (тестте жалған сағат қойылады).
func (s *Service) Now() time.Time { return s.clock.Now() }

// TodayKeys — ағымдағы күн мен ай кілттері. Барлық қабат осыны пайдаланады,
// сондықтан әкімші панелі мен AI шлюзі әрқашан бір күнді көреді.
func (s *Service) TodayKeys() (string, string) { return s.Keys(s.clock.Now()) }

// Location — квота белдеуі.
func (s *Service) Location() *time.Location { return s.loc }

// UsageUnitsByDay — replies charged per usage_date (from..to inclusive), the
// AI-context surcharge included: the cabinet's usage chart.
func (s *Service) UsageUnitsByDay(ctx context.Context, userID, from, to string) (map[string]int, error) {
	return s.repo.UsageUnitsByDay(ctx, userID, from, to)
}

// SuccessfulGenerations — when and where the account's delivered replies and
// composed messages were made since a moment (metadata only).
func (s *Service) SuccessfulGenerations(ctx context.Context, userID string, since time.Time) ([]repository.GenerationStamp, error) {
	return s.repo.SuccessfulGenerations(ctx, userID, since)
}
