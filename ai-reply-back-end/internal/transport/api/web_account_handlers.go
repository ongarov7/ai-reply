package api

import (
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/catalog"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/legal"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/internal/payments/bcc"
	"github.com/aireply/ai-reply-back-end/internal/traits"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
)

type webAccount struct {
	s       *Server
	bank    *bcc.CheckoutService
	catalog *catalog.Service
	prefix  string
	origin  string
	secure  bool
}

// RegisterWebAccount gives the standalone website its own cookie session. None
// of these routes is used by native clients or changes their purchase flow.
func (s *Server) RegisterWebAccount(mux *http.ServeMux, bank *bcc.CheckoutService, prices *catalog.Service) {
	base, err := url.Parse(s.cfg.App.PublicBaseURL)
	if err != nil || base.Host == "" {
		return
	}
	// Browsers omit default ports from Origin, even if the configured public
	// URL explicitly includes :443 (the bank requires it on callback URLs).
	originHost := base.Host
	if base.Scheme == "https" && base.Port() == "443" || base.Scheme == "http" && base.Port() == "80" {
		originHost = base.Hostname()
	}
	a := &webAccount{s: s, bank: bank, catalog: prices, origin: strings.ToLower(base.Scheme + "://" + originHost), secure: base.Scheme == "https"}
	if strings.TrimRight(base.Path, "/") == "/sandbox" {
		a.prefix = "/sandbox"
	}
	ip := func(r *http.Request) string { return httpx.ClientIP(r, s.cfg.App.TrustProxy) }
	requestLimit := middleware.RateLimit(s.limiter, "otp_request", s.cfg.Limits.OTPRequestPerHour, time.Hour, ip)
	verifyLimit := middleware.RateLimit(s.limiter, "otp_verify", s.cfg.Limits.OTPVerifyPerHour, time.Hour, ip)
	userKey := func(r *http.Request) string { u, _ := UserFrom(r.Context()); return u.ID }
	checkoutLimit := middleware.RateLimit(s.limiter, "web_checkout", 10, time.Minute, userKey)
	statusLimit := middleware.RateLimit(s.limiter, "web_order_status", 20, time.Minute, userKey)
	handoffCreateLimit := middleware.RateLimit(s.limiter, "web_handoff_create", 5, time.Minute, userKey)
	handoffConsumeLimit := middleware.RateLimit(s.limiter, "web_handoff_consume", 20, time.Minute, ip)
	post := func(h http.Handler) http.Handler { return a.headers(a.sameOrigin(h)) }
	mux.Handle("POST /account/api/email/request", post(requestLimit(http.HandlerFunc(s.handleEmailOTPRequest))))
	mux.Handle("POST /account/api/email/verify", post(verifyLimit(http.HandlerFunc(a.verify))))
	mux.Handle("POST /account/api/logout", post(http.HandlerFunc(a.logout)))
	mux.Handle("POST /api/v1/web/payment-handoff", a.headers(s.requireUser(handoffCreateLimit(http.HandlerFunc(a.createHandoff)))))
	mux.Handle("POST /account/api/handoff", post(handoffConsumeLimit(http.HandlerFunc(a.consumeHandoff))))
	mux.Handle("GET /account/api/session", a.headers(a.requireSession(http.HandlerFunc(a.session))))
	mux.Handle("POST /account/api/checkout", post(a.requireSession(checkoutLimit(http.HandlerFunc(a.checkout)))))
	mux.Handle("GET /account/api/orders/{id}", a.headers(a.requireSession(statusLimit(http.HandlerFunc(a.order)))))
	mux.Handle("POST /account/api/subscriptions/{id}/cancel", post(a.requireSession(checkoutLimit(http.HandlerFunc(a.cancelSubscription)))))

	// The cabinet: AI context, usage history, consent and profile dictation
	// (docs/web-cabinet-ai-context.md §5.4).
	readLimit := middleware.RateLimit(s.limiter, "web_account_read", 60, time.Minute, userKey)
	saveLimit := middleware.RateLimit(s.limiter, "web_ai_context_save", 30, time.Minute, userKey)
	if s.marketing != nil {
		mux.Handle("GET /account/api/giveaway", a.headers(a.requireSession(readLimit(http.HandlerFunc(a.giveaway)))))
		mux.Handle("POST /account/api/giveaway", post(a.requireSession(saveLimit(http.HandlerFunc(a.giveaway)))))
	}
	if s.aiContext != nil {
		mux.Handle("GET /account/api/ai-context", a.headers(a.requireSession(readLimit(http.HandlerFunc(a.getAIContext)))))
		mux.Handle("POST /account/api/ai-context", post(a.requireSession(saveLimit(http.HandlerFunc(a.saveAIContext)))))
	}
	mux.Handle("GET /account/api/usage", a.headers(a.requireSession(readLimit(http.HandlerFunc(a.usageHistory)))))
	mux.Handle("POST /account/api/consent", post(a.requireSession(saveLimit(http.HandlerFunc(a.saveConsent)))))
	transcribeLimit := middleware.RateLimit(s.limiter, "transcribe", s.cfg.Limits.TranscribePerMinute, time.Minute, userKey)
	mux.Handle("POST /account/api/transcribe", a.headers(a.sameOriginUpload(a.requireSession(transcribeLimit(http.HandlerFunc(a.transcribe))))))
}

func (a *webAccount) createHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedUserID string `json:"expected_user_id"`
		Locale         string `json:"locale"`
		// Target — the page the link opens: "payment" (default) or "account"
		// (the cabinet). Apps send it only with features.ai_context.
		Target string `json:"target"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	page := "/payment"
	switch body.Target {
	case "", "payment":
	case "account":
		page = "/account"
	default:
		httpx.Fail(w, domain.InvalidField("target", "payment or account"))
		return
	}
	user, _ := UserFrom(r.Context())
	if body.ExpectedUserID != user.ID {
		httpx.Error(w, http.StatusConflict, "WEB_ACCOUNT_CHANGED", "The account changed. Open the website again from the app.", nil)
		return
	}
	if !a.secure {
		httpx.Error(w, http.StatusServiceUnavailable, "WEB_HANDOFF_UNAVAILABLE", "Secure website sign-in is unavailable.", nil)
		return
	}
	handoff, err := a.s.auth.CreateWebPaymentHandoff(r.Context(), user.ID, body.Locale)
	if err != nil {
		a.handoffError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"url": a.origin + a.prefix + page + "#handoff=" + handoff.Code, "expires_in": handoff.ExpiresIn})
}

func (a *webAccount) handoffError(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrWebHandoffInvalid) || errors.Is(err, domain.ErrAccountDisabled) {
		httpx.Error(w, http.StatusUnauthorized, "WEB_HANDOFF_INVALID", "This sign-in link is invalid or expired. Sign in by email or open a new link from the app.", nil)
		return
	}
	httpx.Fail(w, err)
}

func (a *webAccount) consumeHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code                 string `json:"code"`
		ConfirmAccountSwitch bool   `json:"confirm_account_switch"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	incoming, err := a.s.auth.PeekWebPaymentHandoff(r.Context(), body.Code)
	if err != nil {
		a.handoffError(w, err)
		return
	}
	var oldToken string
	if cookie, err := r.Cookie(a.cookieName()); err == nil {
		// A cookie containing a native refresh token is never a browser session
		// and must never be revoked by a website account switch.
		current, err := a.s.auth.AuthenticateWebSession(r.Context(), cookie.Value)
		if err == nil {
			oldToken = cookie.Value
			if current.ID != incoming.ID && !body.ConfirmAccountSwitch {
				httpx.Error(w, http.StatusConflict, "WEB_ACCOUNT_SWITCH_REQUIRED", "Confirm switching the website account before continuing.", map[string]any{"email": incoming.Email, "current_email": current.Email})
				return
			}
		} else if !errors.Is(err, domain.ErrUnauthorized) && !errors.Is(err, domain.ErrAccountDisabled) {
			httpx.Fail(w, err)
			return
		}
	}
	session, err := a.s.auth.ConsumeWebPaymentHandoff(r.Context(), body.Code, auth.DeviceInfo{UserAgent: r.UserAgent()})
	if err != nil {
		a.handoffError(w, err)
		return
	}
	if oldToken != "" {
		if _, err := a.s.auth.LogoutSession(r.Context(), oldToken); err != nil {
			// Do not change the browser if the old session could not be ended.
			_, _ = a.s.auth.LogoutSession(r.Context(), session.RefreshToken)
			httpx.Fail(w, err)
			return
		}
	}
	http.SetCookie(w, a.cookie(session.RefreshToken, session.RefreshExpiresAt))
	a.session(w, r.WithContext(WithUser(r.Context(), session.User)))
}

func (a *webAccount) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (a *webAccount) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if strings.ToLower(r.Header.Get("Origin")) != a.origin || r.Header.Get("X-Requested-With") != "AIReplyAccount" || err != nil || media != "application/json" {
			httpx.Error(w, http.StatusForbidden, "WEB_ORIGIN_REQUIRED", "Use the account page to continue.", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *webAccount) cookieName() string {
	if a.prefix != "" {
		return "aireply_web_sandbox_session"
	}
	return "aireply_web_session"
}

func (a *webAccount) cookie(token string, expires time.Time) *http.Cookie {
	c := &http.Cookie{Name: a.cookieName(), Value: token, Path: a.prefix + "/account/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode, Expires: expires}
	if token == "" {
		c.MaxAge = -1
	} else {
		c.MaxAge = int(time.Until(expires).Seconds())
	}
	return c
}

func (a *webAccount) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(a.cookieName())
		if err != nil {
			httpx.Fail(w, domain.ErrUnauthorized)
			return
		}
		user, err := a.s.auth.AuthenticateWebSession(r.Context(), cookie.Value)
		if err != nil {
			http.SetCookie(w, a.cookie("", time.Unix(1, 0)))
			httpx.Fail(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
	})
}

func (a *webAccount) verify(w http.ResponseWriter, r *http.Request) {
	var body emailOTPVerifyRequest
	if err := httpx.Decode(w, r, a.s.cfg.Limits.RequestBodyBytes, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	info := body.Device.toInfo(r)
	info.Platform, info.DeviceID = "web", traits.NewID()
	session, err := a.s.auth.VerifyEmailOTP(r.Context(), body.Email, body.Code, info)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// Changing accounts ends the previous browser session without touching the
	// user's app sessions. A replayed OTP cannot manufacture a session.
	if old, err := r.Cookie(a.cookieName()); err == nil {
		// Only a real website session: a native refresh token someone put in
		// the cookie must not sign an app out.
		if _, err := a.s.auth.AuthenticateWebSession(r.Context(), old.Value); err == nil {
			_, _ = a.s.auth.LogoutSession(r.Context(), old.Value)
		}
	}
	http.SetCookie(w, a.cookie(session.RefreshToken, session.RefreshExpiresAt))
	a.session(w, r.WithContext(WithUser(r.Context(), session.User)))
}

func (a *webAccount) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(a.cookieName()); err == nil {
		// Only a real website session is ended here (never an app's token).
		if _, err := a.s.auth.AuthenticateWebSession(r.Context(), cookie.Value); err == nil {
			if _, err := a.s.auth.LogoutSession(r.Context(), cookie.Value); err != nil {
				httpx.Fail(w, err)
				return
			}
		}
	}
	http.SetCookie(w, a.cookie("", time.Unix(1, 0)))
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type webBankView struct {
	Enabled               bool                   `json:"enabled"`
	Environment           bcc.Environment        `json:"environment"`
	CatalogVersion        int64                  `json:"catalog_version"`
	TermsVersion          string                 `json:"terms_version"`
	Products              []catalog.Product      `json:"products"`
	RecurringEnabled      bool                   `json:"recurring_enabled"`
	RecurringTermsVersion string                 `json:"recurring_terms_version"`
	Subscriptions         []bcc.SubscriptionView `json:"subscriptions"`
	// UnlimitedActive — the account already has unlimited access that works
	// on a computer, so the page disables its Pro offers. With platform
	// scoping, a phone's App Store or Google Play purchase does not count.
	UnlimitedActive bool `json:"unlimited_active"`
}

type webSessionView struct {
	User struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
	Subscription subscriptionDTO `json:"subscription"`
	Usage        usageDTO        `json:"usage"`
	Bank         webBankView     `json:"bank"`
	// Features — what the cabinet may show; Legal — whether AI processing
	// (the microphone) needs the current terms accepted first.
	Features webFeaturesView `json:"features"`
	Legal    webLegalView    `json:"legal"`
}

type webFeaturesView struct {
	AIContext          bool `json:"ai_context"`
	VoiceTranscription bool `json:"voice_transcription"`
}

type webLegalView struct {
	ConsentRequired bool   `json:"consent_required"`
	TermsVersion    string `json:"terms_version"`
	PrivacyVersion  string `json:"privacy_version"`
	TermsURL        string `json:"terms_url"`
	PrivacyURL      string `json:"privacy_url"`
}

func (a *webAccount) session(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	a.s.ensureWelcome(r.Context(), user)
	entitlement, err := a.s.subs.Entitlement(r.Context(), user.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	bank := webBankView{Enabled: a.bank.Enabled(), Environment: a.bank.Environment(), TermsVersion: legal.WebPurchaseTermsVersion, Products: []catalog.Product{}, RecurringEnabled: a.bank.RecurringEnabled(), RecurringTermsVersion: bcc.RecurringTermsVersion}
	bank.Subscriptions, err = a.bank.Subscriptions(r.Context(), user.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if bank.UnlimitedActive, err = a.bank.UnlimitedActive(r.Context(), user.ID); err != nil {
		httpx.Fail(w, err)
		return
	}
	if a.catalog != nil {
		published, err := a.catalog.Published(r.Context())
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		bank.CatalogVersion = published.ID
		for _, p := range published.Products {
			if p.Active && p.AvailableWeb && (p.Kind == "pack" && p.Units > 0 || p.Kind == "subscription" && bank.RecurringEnabled) && p.PriceMinor > 0 && p.Currency == "KZT" {
				bank.Products = append(bank.Products, p)
			}
		}
	}
	view := webSessionView{Subscription: a.s.subscriptionDTO(entitlement), Usage: a.s.usage(entitlement), Bank: bank}
	view.User.ID, view.User.Email = user.ID, user.Email
	view.Features = webFeaturesView{AIContext: a.s.aiContext != nil, VoiceTranscription: a.s.voiceEnabled()}
	// Purchases need this response, so a failed consent lookup only means "ask again".
	consentErr := a.s.users.RequireConsent(r.Context(), user.ID)
	if consentErr != nil && !errors.Is(consentErr, domain.ErrConsentRequired) && r.Context().Err() == nil {
		a.s.log.Warn("web session consent lookup failed", "user_id", user.ID, "error", consentErr.Error())
	}
	view.Legal = webLegalView{ConsentRequired: consentErr != nil, TermsVersion: legal.TermsVersion, PrivacyVersion: legal.PrivacyVersion,
		TermsURL: a.s.cfg.App.PublicBaseURL + "/offer", PrivacyURL: a.s.cfg.App.PublicBaseURL + "/privacy"}
	httpx.JSON(w, http.StatusOK, view)
}

func (a *webAccount) checkout(w http.ResponseWriter, r *http.Request) {
	if !a.bank.Enabled() {
		httpx.Error(w, http.StatusServiceUnavailable, "WEB_PAYMENTS_UNAVAILABLE", "Payments are temporarily unavailable.", nil)
		return
	}
	var body struct {
		ProductCode            string `json:"product_code"`
		ExpectedUserID         string `json:"expected_user_id"`
		ExpectedCatalogVersion int64  `json:"expected_catalog_version"`
		ExpectedPriceMinor     int64  `json:"expected_price_minor"`
		ExpectedUnits          int    `json:"expected_units"`
		TermsVersion           string `json:"terms_version"`
		AcceptTerms            bool   `json:"accept_terms"`
		Locale                 string `json:"locale"`
		AcceptRecurring        bool   `json:"accept_recurring"`
		RecurringTermsVersion  string `json:"recurring_terms_version"`
		RecurringUntil         string `json:"recurring_until"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	u, _ := UserFrom(r.Context())
	if body.ExpectedUserID != u.ID {
		httpx.Error(w, http.StatusConflict, "WEB_ACCOUNT_CHANGED", "The account changed. Check the recipient before continuing.", nil)
		return
	}
	if !body.AcceptTerms {
		httpx.Error(w, http.StatusConflict, "WEB_TERMS_CHANGED", "Accept the purchase terms before continuing.", nil)
		return
	}
	o, err := a.bank.StartExpected(r.Context(), u.ID, body.ProductCode, r.Header.Get("Idempotency-Key"), bcc.ExpectedQuote{
		CatalogVersion: body.ExpectedCatalogVersion, PriceMinor: body.ExpectedPriceMinor,
		Units: body.ExpectedUnits, Currency: "KZT", TermsVersion: body.TermsVersion,
		Locale: body.Locale, RecurringConsent: body.AcceptRecurring, RecurringTermsVersion: body.RecurringTermsVersion, RecurringUntil: body.RecurringUntil,
	})
	if err != nil {
		var conflict *domain.ConflictError
		if errors.As(err, &conflict) && (conflict.Field == "quote" || conflict.Field == "terms_version") {
			code := "WEB_QUOTE_CHANGED"
			if conflict.Field == "terms_version" {
				code = "WEB_TERMS_CHANGED"
			}
			httpx.Error(w, http.StatusConflict, code, "The offer changed. Review the current terms before continuing.", conflict.Details())
			return
		}
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, o)
}

func (a *webAccount) cancelSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedUserID string `json:"expected_user_id"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	user, _ := UserFrom(r.Context())
	if body.ExpectedUserID != user.ID {
		httpx.Error(w, http.StatusConflict, "WEB_ACCOUNT_CHANGED", "The account changed. Refresh before continuing.", nil)
		return
	}
	if err := a.bank.CancelSubscription(r.Context(), user.ID, r.PathValue("id")); err != nil {
		httpx.Fail(w, err)
		return
	}
	a.session(w, r)
}

func (a *webAccount) order(w http.ResponseWriter, r *http.Request) {
	if !a.bank.Enabled() {
		httpx.Error(w, http.StatusServiceUnavailable, "WEB_PAYMENTS_UNAVAILABLE", "Payments are temporarily unavailable.", nil)
		return
	}
	u, _ := UserFrom(r.Context())
	o, err := a.bank.Status(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}
