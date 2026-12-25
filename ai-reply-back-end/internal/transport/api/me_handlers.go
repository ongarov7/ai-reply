package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/ai"
	"github.com/aireply/ai-reply-back-end/internal/credits"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/legal"
	"github.com/aireply/ai-reply-back-end/internal/phone"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
	"github.com/aireply/ai-reply-back-end/internal/users"
)

type meResponse struct {
	User         userDTO          `json:"user"`
	Profile      profileDTO       `json:"profile"`
	Subscription subscriptionDTO  `json:"subscription"`
	Usage        usageDTO         `json:"usage"`
	LegalConsent *legalConsentDTO `json:"legal_consent,omitempty"`
}

// handleMe — профиль, тариф және квота бір сұраныста.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	s.writeMe(w, r, user)
}

// writeMe — /me жауабын жинайды (пошта қосылғаннан кейін де осы пішін қайтады).
func (s *Server) writeMe(w http.ResponseWriter, r *http.Request, user domain.User) {
	// Тіркелу кезінде берілмей қалған бонус осы жерде қалпына келеді.
	s.ensureWelcome(r.Context(), user)
	profile, err := s.users.Profile(r.Context(), user.ID)
	if err != nil {
		if !writeClientClosed(w, r, err) {
			httpx.Fail(w, err)
		}
		return
	}
	entitlement, err := s.subs.Entitlement(r.Context(), user.ID)
	if err != nil {
		if !writeClientClosed(w, r, err) {
			httpx.Fail(w, err)
		}
		return
	}
	consent, err := s.currentLegalConsent(r, user.ID)
	if err != nil {
		if !writeClientClosed(w, r, err) {
			httpx.Fail(w, err)
		}
		return
	}
	usage := s.usageForDevice(r.Context(), user, DeviceFrom(r.Context()), entitlement)
	httpx.JSON(w, http.StatusOK, meResponse{
		User:         s.userDTO(r.Context(), user, profile),
		Profile:      toProfileDTO(profile),
		Subscription: s.subscriptionDTO(entitlement),
		Usage:        usage,
		LegalConsent: consent,
	})
}

// usage — квота және баланс (/me, /me/usage, сессия, төлем).
func (s *Server) usage(e domain.Entitlement) usageDTO {
	return toUsageDTO(e, s.cfg.App.Timezone, s.cfg.App.Location())
}

// ensureWelcome — сәлемдесу бонусының жалқау жөндеуі (қатесі журналда ғана).
func (s *Server) ensureWelcome(ctx context.Context, user domain.User) {
	if s.credits != nil {
		s.credits.EnsureWelcome(ctx, user)
	}
}

type creditsResponse struct {
	Balance creditsBalanceDTO `json:"balance"`
	Entries []ledgerEntryDTO  `json:"entries"`
}

// handleCredits — бонус, кредиттер, pass және журналдың соңғы 50 жазбасы.
func (s *Server) handleCredits(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	if s.credits == nil {
		httpx.Fail(w, domain.ErrNotFound)
		return
	}
	entitlement, err := s.subs.Entitlement(r.Context(), user.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	balance := entitlement.Balance
	ledger, err := s.credits.Ledger(r.Context(), user.ID, credits.LedgerLimit)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	usage := usageDTO{}
	usage.withBalance(balance, s.cfg.App.Location())
	out := creditsResponse{
		Balance: creditsBalanceDTO{Welcome: usage.Welcome, Credits: usage.Credits, Pass: usage.Pass},
		Entries: make([]ledgerEntryDTO, 0, len(ledger)),
	}
	for _, e := range ledger {
		out.Entries = append(out.Entries, ledgerEntryDTO{Entry: e.Entry, Delta: e.Delta, Kind: e.Kind,
			CreatedAt: e.CreatedAt.Format(time.RFC3339)})
	}
	httpx.JSON(w, http.StatusOK, out)
}

// userDTO — қолданушы және оның кіру тәсілдері (email, google, apple, phone).
func (s *Server) userDTO(ctx context.Context, user domain.User, profile domain.Profile) userDTO {
	dto := toUserDTO(user, profile)
	if methods, err := s.users.SignInMethods(ctx, user.ID); err == nil {
		dto.AuthProviders = methods
	}
	if user.Phone != "" {
		if verified, err := s.users.HasVerifiedPhone(ctx, user.ID, user.Phone); err == nil && verified {
			dto.VerifiedPhone = user.Phone
		}
	}
	return dto
}

func (s *Server) currentLegalConsent(r *http.Request, userID string) (*legalConsentDTO, error) {
	consent, err := s.users.CurrentLegalConsent(r.Context(), userID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dto := toLegalConsentDTO(consent)
	return &dto, nil
}

type legalConsentRequest struct {
	TermsVersion   string `json:"terms_version"`
	PrivacyVersion string `json:"privacy_version"`
	Locale         string `json:"locale"`
	Platform       string `json:"platform"`
	AppVersion     string `json:"app_version"`
}

func (s *Server) handleSaveLegalConsent(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	var body legalConsentRequest
	if err := httpx.Decode(w, r, s.cfg.Limits.RequestBodyBytes, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	consent, err := s.users.SaveLegalConsent(r.Context(), user.ID, users.LegalConsentInput{
		TermsVersion:   body.TermsVersion,
		PrivacyVersion: body.PrivacyVersion,
		Locale:         body.Locale,
		Platform:       body.Platform,
		AppVersion:     body.AppVersion,
	})
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toLegalConsentDTO(consent))
}

// handleWithdrawLegalConsent — AI өңдеуге келісімді кері қайтару (Баптаулар ▸ Құпиялық).
// Идемпотентті: келісім болмаса да {"ok": true}.
func (s *Server) handleWithdrawLegalConsent(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	if err := s.users.WithdrawLegalConsent(r.Context(), user.ID); err != nil {
		httpx.Fail(w, err)
		return
	}
	s.log.Info("legal consent withdrawn", "user_id", user.ID)
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// updateMeRequest — users.ProfileUpdate-ке тікелей айналады: өрістері мен
// олардың реті бірдей болуы керек.
type updateMeRequest struct {
	DisplayName      *string   `json:"display_name"`
	Role             *string   `json:"role"`
	Description      *string   `json:"description"`
	PreferredTone    *string   `json:"preferred_tone"`
	BusinessOffering *string   `json:"business_offering"`
	BusinessSummary  *string   `json:"business_summary"`
	BusinessRules    *[]string `json:"business_rules"`
	Locale           *string   `json:"locale"`
	Timezone         *string   `json:"timezone"`
	Completed        *bool     `json:"onboarding_completed"`
	// Жаңа клиенттер тек features.sender_profile=true болса жібереді.
	GrammaticalGender *string `json:"grammatical_gender"`
	OnboardingVersion *int    `json:"onboarding_version"`
	// Тек features.preferred_language=true болса жіберіледі.
	PreferredLanguage *string `json:"preferred_language"`
}

// handleUpdateMe — тіркеуді аяқтау немесе профильді өңдеу.
func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	var body updateMeRequest
	if err := httpx.Decode(w, r, s.cfg.Limits.RequestBodyBytes, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	profile, err := s.users.UpdateProfile(r.Context(), user.ID, users.ProfileUpdate(body))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toProfileDTO(profile))
}

// handleUsage — квота күйі (клиенттің есебіне сенбейміз).
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	entitlement, err := s.subs.Entitlement(r.Context(), user.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, s.usageForDevice(r.Context(), user, DeviceFrom(r.Context()), entitlement))
}

// handleSubscription — ағымдағы тариф.
func (s *Server) handleSubscription(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	entitlement, err := s.subs.Entitlement(r.Context(), user.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, s.subscriptionDTO(entitlement))
}

// handlePlans — клиентке көрінетін тарифтер.
//
// Only plans the admin left enabled and visible. A hidden plan is not listed
// at all; people already on it still get it from /me/subscription.
func (s *Server) handlePlans(w http.ResponseWriter, r *http.Request) {
	list, err := s.plans.Listed(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	purchases := s.payments.PurchasesEnabled(r.Context())
	out := make([]planDTO, 0, len(list))
	for _, p := range list {
		dto := toPlanDTO(p)
		dto.Purchasable = purchases && !p.IsFree
		out = append(out, dto)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"plans": out, "purchases_enabled": purchases})
}

type countryDTO struct {
	ISO     string `json:"iso"`
	Dial    string `json:"dial_code"`
	Name    string `json:"name"`
	Example string `json:"example"`
}

// iapAvailable — бұл платформада пакет не pass сатып алуға бола ма.
func (s *Server) iapAvailable(ctx context.Context, platform string) bool {
	return s.iap != nil && s.iap.Available(ctx, platform)
}

// welcomeBonusOn — жаңа тіркелгілер бонус ала ма.
func (s *Server) welcomeBonusOn(ctx context.Context) bool {
	return s.credits != nil && s.credits.WelcomeSettings(ctx).Units > 0
}

// handleConfig — клиентке қажет сервер параметрлері (құпиясыз).
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	countries := make([]countryDTO, 0, len(phone.Countries()))
	for _, c := range phone.Countries() {
		countries = append(countries, countryDTO{ISO: c.ISO, Dial: "+" + c.Dial, Name: c.NameEN, Example: c.Example})
	}
	current := s.limits.Current(r.Context())
	httpx.JSON(w, http.StatusOK, map[string]any{
		"locales":        domain.Locales,
		"default_locale": "en",
		"timezone":       s.cfg.App.Timezone,
		// Character limits the apps validate against before sending anything.
		// The server enforces the same values; the admin panel changes them.
		"max_source_characters":  current.SourceChars,
		"max_instruction_length": current.InstructionChars,
		// A dictated instruction (instruction_source "voice") may be this long.
		"max_voice_instruction_length": current.InstructionLimit(true),
		"mac_context_limits": map[string]any{
			"profile_characters": ai.MacProfileCharacters, "reference_characters": ai.MacReferenceCharacters,
			"references": ai.MacReferenceCount, "context_bytes": ai.MacContextBytes,
			"input_token_budget": s.cfg.MacContext.InputTokenBudget, "output_characters": []int{400, 600},
		},
		// What this server understands, so a newer app never sends a field an
		// older server would reject (request bodies disallow unknown fields).
		"features": map[string]bool{
			"reply_preferences": true,
			// POST /api/v1/ai/compose — writing a new message from an instruction.
			"compose":                true,
			"mac_context_generation": s.cfg.MacContext.Enabled,
			// The same local context for macOS and Windows sessions; Windows apps
			// read only this name, so an older server never gets their context.
			"desktop_context_generation": s.cfg.MacContext.Enabled,
			// profile.grammatical_gender and input_language on /ai/reply and
			// /ai/compose; grammatical_gender and onboarding_version on /me.
			"sender_profile": true,
			// POST /api/v1/ai/polish — a cleaner version of the user's own note.
			"instruction_polish": s.cfg.AI.PolishEnabled,
			// POST /api/v1/ai/transcribe — the keyboard's voice input (an OpenAI
			// key is set and TRANSCRIBE_ENABLED is not false).
			"voice_transcription":          s.voiceEnabled(),
			"voice_realtime_transcription": s.realtimeVoiceEnabled(),
			// instruction_source "voice" on /ai/reply and /ai/compose: a dictated
			// instruction gets max_voice_instruction_length characters.
			"voice_instruction": true,
			// POST /api/v1/analytics/events — onboarding and settings events.
			"product_events": s.cfg.Analytics.ProductEventsEnabled,
			// Sign-in methods this server accepts right now.
			"email_otp":      s.auth.EmailDelivery() != "off",
			"whatsapp_otp":   s.auth.WhatsAppEnabled(),
			"whatsapp_link":  s.auth.WhatsAppEnabled(),
			"google_sign_in": s.auth.GoogleEnabled(),
			"apple_sign_in":  s.auth.AppleEnabled(),
			// POST /api/v1/installations and the notification preferences;
			// push says whether this server can actually deliver (FCM set up).
			"installations":      s.installations != nil,
			"push_notifications": s.notifications != nil && s.notifications.Ready(),
			"notification_inbox": s.notifications != nil,
			// preferred_language on PATCH|POST /me and in user.
			"preferred_language": true,
			// Plans can be bought right now (admin switch + verified billing).
			// /api/v1/plans lists only visible plans and marks each purchasable.
			"purchases": s.payments.PurchasesEnabled(r.Context()),
			// POST /api/v1/ai/reports — reporting a generated text.
			"ai_reports": true,
			// DELETE /api/v1/me and POST /api/v1/me/delete.
			"account_deletion": true,
			// New accounts get the welcome bonus (admin setting welcome_bonus_units > 0).
			"welcome_bonus": s.welcomeBonusOn(r.Context()),
			// usage.welcome, credits, pass, remaining_total, bucket; GET /api/v1/me/credits;
			// limit errors carry welcome_remaining, credits_remaining, pass_active, can_buy.
			"credits": true,
			// Idempotency-Key on /ai/reply and /ai/compose: one charge per user action.
			"idempotent_generation": true,
			// PUT /api/v1/installations/{id}/diagnostics — keyboard and permission state.
			"permission_diagnostics": s.installations != nil,
			// Reminder pushes (onboarding, keyboard, paste help) are switched on in the admin panel.
			"push_reminders": s.notifications != nil && s.notifications.RemindersEnabled(r.Context()),
			// /api/v1/support/*: the chat with a support operator.
			"support_chat": s.support != nil,
			// Response packs and passes can be bought on this platform right now:
			// the store integration is configured, an admin switched iap_enabled on
			// and at least one active product has units and this store's id.
			"iap_ios":     s.iapAvailable(r.Context(), domain.PlatformIOS),
			"iap_android": s.iapAvailable(r.Context(), domain.PlatformAndroid),
			// GET|PUT|POST /api/v1/me/ai-context; every reply and compose uses the
			// account AI context saved in the website cabinet; units and
			// context_applied on their responses (docs/web-cabinet-ai-context.md).
			"ai_context":       s.aiContext != nil,
			"screenshot_reply": s.screenshots != nil,
			"screenshot_image": s.screenshots != nil && s.screenshots.Policy(r.Context()).ImageEnabled,
		},
		"ai_context_pricing": s.aiContextPricing(r),
		"screenshot":         s.screenshotConfig(r),
		"demo_mode":          s.cfg.Auth.DemoMode,
		"payment_mode":       s.payments.Mode(),
		"countries":          countries,
		"legal": map[string]string{
			"terms_version":   legal.TermsVersion,
			"privacy_version": legal.PrivacyVersion,
			"terms_url":       s.cfg.App.PublicBaseURL + "/offer",
			"privacy_url":     s.cfg.App.PublicBaseURL + "/privacy",
			// "" when CONTACT_EMAIL is not set: the apps then show only the support page.
			"contact_email":        s.cfg.App.ContactEmail(),
			"support_url":          s.cfg.App.PublicBaseURL + "/support",
			"account_deletion_url": s.cfg.App.PublicBaseURL + "/account/delete",
			// Who writes the replies; the consent screen names it.
			"ai_provider": legal.AIProvider,
		},
	})
}

type registerDeviceRequest struct {
	DeviceID   string `json:"device_id"`
	Platform   string `json:"platform"`
	AppVersion string `json:"app_version"`
	OSVersion  string `json:"os_version"`
	Model      string `json:"model"`
	Locale     string `json:"locale"`
	PushToken  string `json:"push_token"`
	PushOn     bool   `json:"push_enabled"`
}

// handleRegisterDevice — құрылғыны тіркеу (push дайындығы).
func (s *Server) handleRegisterDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	var body registerDeviceRequest
	if err := httpx.Decode(w, r, s.cfg.Limits.RequestBodyBytes, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	device, err := s.users.RegisterDevice(r.Context(), domain.Device{
		ID:         body.DeviceID,
		UserID:     user.ID,
		Platform:   body.Platform,
		AppVersion: body.AppVersion,
		OSVersion:  body.OSVersion,
		Model:      body.Model,
		Locale:     body.Locale,
		PushToken:  body.PushToken,
		PushOn:     body.PushOn,
	})
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toDeviceDTO(device))
}

// handleListDevices — тіркелген құрылғылар.
func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	list, err := s.users.Devices(r.Context(), user.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	out := make([]deviceDTO, 0, len(list))
	for _, d := range list {
		out = append(out, toDeviceDTO(d))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"devices": out})
}

// handleDeleteDevice — құрылғыны өшіру.
func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	if s.proDevices != nil {
		handled, err := s.proDevices.RevokeRegisteredDevice(r.Context(), user.ID, r.PathValue("id"), DeviceFrom(r.Context()))
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if handled {
			httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
	}
	if err := s.users.RemoveDevice(r.Context(), user.ID, r.PathValue("id")); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// aiContextPricing — the context surcharge in effect (null without the feature).
func (s *Server) aiContextPricing(r *http.Request) any {
	if s.aiContext == nil {
		return nil
	}
	return s.aiContext.Pricing(r.Context())
}
