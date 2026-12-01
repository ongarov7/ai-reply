// Package users — профиль және құрылғылар.
package users

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/legal"
	"github.com/aireply/ai-reply-back-end/internal/repository"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

// Service — қолданушы деректері.
type Service struct {
	repo  *repository.Store
	apple AppleRevoker
	log   *slog.Logger
	clock traits.Clock
}

// AppleRevoker — Sign in with Apple токенін кері қайтарады (appleid.Revoker).
type AppleRevoker interface {
	Revoke(ctx context.Context, authorizationCode string) error
}

// New — қызмет.
func New(repo *repository.Store) *Service {
	return &Service{repo: repo, log: slog.New(slog.DiscardHandler), clock: traits.SystemClock{}}
}

// WithAppleRevoker — тіркелгі жойылғанда Apple токенін кері қайтару (nil — кілт бапталмаған).
func (s *Service) WithAppleRevoker(r AppleRevoker) *Service { s.apple = r; return s }

// WithLogger — журнал (тек метадерек).
func (s *Service) WithLogger(log *slog.Logger) *Service { s.log = log; return s }

// WithClock — тестке.
func (s *Service) WithClock(c traits.Clock) *Service { s.clock = c; return s }

// SignInMethods — қолданушының кіру тәсілдері.
func (s *Service) SignInMethods(ctx context.Context, userID string) ([]string, error) {
	return s.repo.SignInMethods(ctx, userID)
}

func (s *Service) HasVerifiedPhone(ctx context.Context, userID, phone string) (bool, error) {
	return s.repo.HasVerifiedPhone(ctx, userID, phone)
}

// Profile — профильді оқу.
func (s *Service) Profile(ctx context.Context, userID string) (domain.Profile, error) {
	return s.repo.Profile(ctx, userID)
}

// ProfileUpdate — тіркеуді аяқтау/өңдеу сұранысы.
//
// The API converts its request type into this one directly, so the two keep
// identical fields in identical order (transport/api updateMeRequest).
type ProfileUpdate struct {
	DisplayName      *string
	Role             *string
	Description      *string
	PreferredTone    *string
	BusinessOffering *string
	BusinessSummary  *string
	BusinessRules    *[]string
	Locale           *string
	Timezone         *string
	Completed        *bool
	// GrammaticalGender — male | female | unspecified; басқа мән — қате.
	GrammaticalGender *string
	// OnboardingVersion — 0…1000; сақталатыны ескі мән мен жаңасының үлкені.
	OnboardingVersion *int
	// PreferredLanguage — kk | ru | en | uz ("ru-KZ", "RU" де қабылданады); басқасы — қате.
	PreferredLanguage *string
}

// UpdateProfile — тек берілген өрістер өзгереді.
func (s *Service) UpdateProfile(ctx context.Context, userID string, in ProfileUpdate) (domain.Profile, error) {
	preferred := ""
	if in.PreferredLanguage != nil {
		// Checked before anything is written: a rejected request changes nothing.
		if preferred = domain.NormalizePreferredLanguage(*in.PreferredLanguage); preferred == "" {
			return domain.Profile{}, domain.InvalidField("preferred_language", "use kk, ru, en or uz")
		}
	}
	profile, err := s.repo.Profile(ctx, userID)
	if err != nil {
		return domain.Profile{}, err
	}
	profile.UserID = userID

	if in.DisplayName != nil {
		profile.DisplayName = traits.Clamp(*in.DisplayName, 80)
	}
	if in.Role != nil {
		profile.Role = traits.Clamp(*in.Role, 120)
	}
	if in.Description != nil {
		profile.Description = traits.Clamp(*in.Description, 1000)
	}
	if in.PreferredTone != nil {
		tone := strings.ToLower(strings.TrimSpace(*in.PreferredTone))
		if !traits.OneOf(tone, "natural", "friendly", "professional", "formal", "short") {
			return domain.Profile{}, domain.ErrInvalidRequest
		}
		profile.PreferredTone = tone
	}
	if in.BusinessOffering != nil {
		profile.BusinessOffering = traits.Clamp(*in.BusinessOffering, 120)
	}
	if in.BusinessSummary != nil {
		profile.BusinessSummary = traits.Clamp(*in.BusinessSummary, 400)
	}
	if in.BusinessRules != nil {
		rules := make([]string, 0, 8)
		for _, r := range *in.BusinessRules {
			if r = traits.Clamp(r, 200); r != "" {
				rules = append(rules, r)
			}
			if len(rules) == 8 {
				break
			}
		}
		profile.BusinessRules = rules
	}
	if in.Completed != nil {
		profile.OnboardingCompleted = *in.Completed
	}
	if in.GrammaticalGender != nil {
		gender := strings.ToLower(strings.TrimSpace(*in.GrammaticalGender))
		if !domain.IsGrammaticalGender(gender) {
			return domain.Profile{}, domain.ErrInvalidRequest
		}
		profile.GrammaticalGender = gender
	}
	if in.OnboardingVersion != nil {
		version := *in.OnboardingVersion
		if version < 0 || version > domain.MaxOnboardingVersion {
			return domain.Profile{}, domain.ErrInvalidRequest
		}
		// Ескі құрылғы нұсқаны кері түсіре алмайды.
		if version > profile.OnboardingVersion {
			profile.OnboardingVersion = version
		}
	}
	if err := s.repo.SaveProfile(ctx, profile); err != nil {
		return domain.Profile{}, err
	}

	if in.Locale != nil || in.Timezone != nil {
		locale, timezone := "", ""
		if in.Locale != nil {
			locale = domain.NormalizeLocale(*in.Locale)
		}
		if in.Timezone != nil {
			timezone = traits.Clamp(*in.Timezone, 64)
		}
		if err := s.repo.UpdateUserMeta(ctx, userID, "", "", "", locale, timezone); err != nil {
			return domain.Profile{}, err
		}
	}
	if preferred != "" {
		if err := s.repo.UpdatePreferredLanguage(ctx, userID, preferred); err != nil {
			return domain.Profile{}, err
		}
	}
	return profile, nil
}

// RegisterDevice — құрылғыны тіркеу (push негізі).
func (s *Service) RegisterDevice(ctx context.Context, d domain.Device) (domain.Device, error) {
	d.Platform = strings.ToLower(strings.TrimSpace(d.Platform))
	if d.Platform != "" && !clientPlatform(d.Platform) {
		return domain.Device{}, domain.ErrInvalidRequest
	}
	d.AppVersion = traits.Clamp(d.AppVersion, 32)
	d.OSVersion = traits.Clamp(d.OSVersion, 32)
	d.Model = traits.Clamp(d.Model, 64)
	d.PushToken = traits.Clamp(d.PushToken, 512)
	return s.repo.UpsertDevice(ctx, d)
}

// Devices — қолданушының құрылғылары.
func (s *Service) Devices(ctx context.Context, userID string) ([]domain.Device, error) {
	return s.repo.DevicesByUser(ctx, userID)
}

// RemoveDevice — құрылғыны өшіру.
func (s *Service) RemoveDevice(ctx context.Context, userID, deviceID string) error {
	return s.repo.RevokeDevice(ctx, userID, deviceID)
}

// clientPlatform — the apps that register devices and accept the documents:
// the mobile apps, the website and the desktop apps.
func clientPlatform(p string) bool {
	return traits.OneOf(p, domain.PlatformIOS, domain.PlatformAndroid, domain.PlatformWeb,
		domain.PlatformMacOS, domain.PlatformWindows)
}

// LegalConsentInput identifies the public documents accepted in a client.
type LegalConsentInput struct {
	TermsVersion   string
	PrivacyVersion string
	Locale         string
	Platform       string
	AppVersion     string
}

// SaveLegalConsent validates and stores acceptance for the current documents.
func (s *Service) SaveLegalConsent(ctx context.Context, userID string, in LegalConsentInput) (domain.LegalConsent, error) {
	if strings.TrimSpace(in.TermsVersion) != legal.TermsVersion ||
		strings.TrimSpace(in.PrivacyVersion) != legal.PrivacyVersion {
		return domain.LegalConsent{}, domain.ErrInvalidRequest
	}
	platform := strings.ToLower(strings.TrimSpace(in.Platform))
	if !clientPlatform(platform) {
		return domain.LegalConsent{}, domain.ErrInvalidRequest
	}
	now := time.Now().UTC()
	return s.repo.SaveLegalConsent(ctx, domain.LegalConsent{
		UserID:         userID,
		TermsVersion:   legal.TermsVersion,
		PrivacyVersion: legal.PrivacyVersion,
		AcceptedAt:     now,
		Locale:         domain.NormalizeLocale(strings.ToLower(strings.TrimSpace(in.Locale))),
		Platform:       platform,
		AppVersion:     traits.Clamp(in.AppVersion, 32),
		CreatedAt:      now,
	})
}

// CurrentLegalConsent returns acceptance for the public versions served now.
func (s *Service) CurrentLegalConsent(ctx context.Context, userID string) (domain.LegalConsent, error) {
	return s.repo.LegalConsent(ctx, userID, legal.TermsVersion, legal.PrivacyVersion)
}

// RequireConsent — ErrConsentRequired, if the account has not accepted the
// documents served now (or withdrew that acceptance). AI requests check it.
func (s *Service) RequireConsent(ctx context.Context, userID string) error {
	_, err := s.CurrentLegalConsent(ctx, userID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrConsentRequired
	}
	return err
}

// WithdrawLegalConsent — келісімді кері қайтару: жазба қалады, бірақ AI сұраныстары
// қайта келісім берілгенше тоқтайды. Тіркелгі сақталады.
func (s *Service) WithdrawLegalConsent(ctx context.Context, userID string) error {
	_, err := s.repo.WithdrawLegalConsents(ctx, userID, s.clock.Now())
	return err
}

// appleRevokeTimeout — Apple-ге екі сұраныс; жою оны күтіп қалмауы керек.
const appleRevokeTimeout = 15 * time.Second

// Тіркелгіні жою сұранысының көзі (журнал үшін).
const (
	DeletedInApp = "app"
	DeletedOnWeb = "web"
)

// DeleteResult — жою нәтижесі.
type DeleteResult struct {
	// AppleTokenRevoked — Sign in with Apple токені Apple-де кері қайтарылды.
	AppleTokenRevoked bool
}

// DeleteAccount — тіркелгіні және оның серверлік деректерін бірден, қайтарусыз жояды.
//
// With appleCode (a fresh authorization code the iOS app gets right before
// it asks) and an Apple identity on the account, the Apple tokens are revoked
// first, as App Store Review requires. A revocation failure is logged and
// reported, never a reason to keep the account. Afterwards every access and
// refresh token of the account answers 401. One metadata-only log line
// records the deletion: the account id, never the address.
func (s *Service) DeleteAccount(ctx context.Context, userID, appleCode, source string) (DeleteResult, error) {
	var result DeleteResult
	if appleCode = strings.TrimSpace(appleCode); appleCode != "" {
		methods, err := s.repo.SignInMethods(ctx, userID)
		if err != nil {
			return DeleteResult{}, err
		}
		switch {
		case !traits.OneOf(domain.IdentityApple, methods...):
			// A code from an account that never used Apple here: nothing to revoke.
		case s.apple == nil:
			s.log.Warn("apple token not revoked: APPLE_TEAM_ID, APPLE_KEY_ID and APPLE_PRIVATE_KEY are not set",
				"user_id", userID)
		default:
			revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), appleRevokeTimeout)
			err := s.apple.Revoke(revokeCtx, appleCode)
			cancel()
			if err != nil {
				s.log.Warn("apple token revocation failed", "user_id", userID, "error", err.Error())
			} else {
				result.AppleTokenRevoked = true
			}
		}
	}
	// The person asked for it: a dropped connection does not stop it halfway.
	if err := s.repo.DeleteUserAccount(context.WithoutCancel(ctx), userID, s.clock.Now()); err != nil {
		return result, err
	}
	s.log.Info("account deleted", "user_id", userID, "source", source,
		"apple_token_revoked", result.AppleTokenRevoked)
	return result, nil
}
