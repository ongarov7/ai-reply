package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/ai"
	"github.com/aireply/ai-reply-back-end/internal/aicontext"
	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/credits"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/iap"
	"github.com/aireply/ai-reply-back-end/internal/installations"
	"github.com/aireply/ai-reply-back-end/internal/limits"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/payments"
	"github.com/aireply/ai-reply-back-end/internal/plans"
	"github.com/aireply/ai-reply-back-end/internal/prodevices"
	"github.com/aireply/ai-reply-back-end/internal/productevents"
	"github.com/aireply/ai-reply-back-end/internal/reports"
	"github.com/aireply/ai-reply-back-end/internal/screenshot"
	"github.com/aireply/ai-reply-back-end/internal/subscriptions"
	"github.com/aireply/ai-reply-back-end/internal/support"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
	"github.com/aireply/ai-reply-back-end/internal/users"
)

// Pinger — дерекқордың дайындығын тексеру.
type Pinger func(context.Context) error

// PurchaseOptions — лимит біткенде қолданба жауап сатып алуды ұсына ала ма (details.can_buy).
//
// iap.Service implements it per platform: products an admin configured, a
// verified store integration and the iap_enabled switch. Without it can_buy is
// always false.
type PurchaseOptions interface {
	CanBuy(ctx context.Context, user domain.User, platform string) bool
}

// Server — мобильді API.
type Server struct {
	marketing     *marketing.Service
	cfg           config.Config
	auth          *auth.Service
	users         *users.Service
	plans         *plans.Service
	subs          *subscriptions.Service
	ai            *ai.Service
	limits        *limits.Service
	payments      *payments.Service
	events        *productevents.Service
	installations *installations.Service
	notifications *notifications.Service
	reports       *reports.Service
	proDevices    *prodevices.Service
	credits       *credits.Service
	iap           *iap.Service
	purchases     PurchaseOptions
	support       *support.Service
	aiContext     *aicontext.Service
	screenshots   *screenshot.Service
	limiter       *middleware.Limiter
	ping          Pinger
	log           *slog.Logger
}

// Deps — сервер тәуелділіктері.
type Deps struct {
	Marketing     *marketing.Service
	Config        config.Config
	Auth          *auth.Service
	Users         *users.Service
	Plans         *plans.Service
	Subs          *subscriptions.Service
	AI            *ai.Service
	Limits        *limits.Service
	Payments      *payments.Service
	Events        *productevents.Service
	Installations *installations.Service
	Notifications *notifications.Service
	// Reports — AI жауабына шағымдар (POST /api/v1/ai/reports).
	Reports *reports.Service
	// Support — қолдау чаты (/api/v1/support/*, features.support_chat).
	Support *support.Service
	Limiter *middleware.Limiter
	Ping    Pinger
	Log     *slog.Logger
	// Credits — сәлемдесу бонусы, кредиттер және олардың журналы.
	ProDevices *prodevices.Service
	Credits    *credits.Service
	// IAP — App Store / Google Play сатып алулары (/api/v1/iap/*, features.iap_ios, features.iap_android).
	IAP *iap.Service
	// Purchases — лимит қатесіндегі can_buy (nil — IAP-тан, ол да жоқ болса сатып алу жоқ).
	Purchases PurchaseOptions
	// AIContext — the account AI context (website cabinet) added to every
	// generation, /api/v1/me/ai-context and features.ai_context (nil — off).
	AIContext *aicontext.Service
	// Screenshots enables the legacy screenshot endpoints when supplied.
	Screenshots *screenshot.Service
}

// New — API сервері.
func New(d Deps) *Server {
	purchases := d.Purchases
	if purchases == nil && d.IAP != nil {
		purchases = d.IAP
	}
	return &Server{
		marketing: d.Marketing, cfg: d.Config, auth: d.Auth, users: d.Users, plans: d.Plans, subs: d.Subs,
		ai: d.AI, limits: d.Limits, payments: d.Payments, events: d.Events,
		installations: d.Installations, notifications: d.Notifications, reports: d.Reports,
		proDevices: d.ProDevices, credits: d.Credits, iap: d.IAP, purchases: purchases, support: d.Support, aiContext: d.AIContext,
		screenshots: d.Screenshots,
		limiter:     d.Limiter, ping: d.Ping,
		log: d.Log,
	}
}

// Register — маршруттарды негізгі mux-қа қосады.
func (s *Server) Register(mux *http.ServeMux) {
	// Денсаулық тексерулері — балансерге арналған, аутентификациясыз. Орта аты
	// (production, staging) айтылмайды: ол сырттағы ешкімге керек емес.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.ping != nil {
			if err := s.ping(r.Context()); err != nil {
				httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false})
				return
			}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	ip := func(r *http.Request) string { return httpx.ClientIP(r, s.cfg.App.TrustProxy) }
	limits := s.cfg.Limits

	otpRequest := middleware.RateLimit(s.limiter, "otp_request", limits.OTPRequestPerHour, time.Hour, ip)
	otpVerify := middleware.RateLimit(s.limiter, "otp_verify", limits.OTPVerifyPerHour, time.Hour, ip)
	generic := middleware.RateLimit(s.limiter, "generic", limits.GenericPerMinute, time.Minute, ip)
	perUser := func(r *http.Request) string {
		if u, ok := UserFrom(r.Context()); ok {
			return u.ID
		}
		return httpx.ClientIP(r, s.cfg.App.TrustProxy)
	}
	// Every active app refreshes its token at least every 15 minutes and reads
	// /config on launch, and carrier NAT puts thousands of phones behind one
	// address: these get wide per-address buckets of their own. The refresh token
	// itself gates /auth/refresh (reuse revokes the whole family).
	refreshLimit := middleware.RateLimit(s.limiter, "auth_refresh", limits.GenericPerMinute*sharedAddressFactor, time.Minute, ip)
	sharedAddress := middleware.RateLimit(s.limiter, "app_start", limits.GenericPerMinute*sharedAddressFactor, time.Minute, ip)
	// App error reports: a crash loop on many phones must not flood the log or the alert channel.
	clientErrorsPerAddress := middleware.RateLimit(s.limiter, "client_errors_ip", 120, time.Hour, ip)
	// One budget for every app together: a flood of fake reports cannot crowd
	// the server's own alerts out of the channel (the apps retry next launch).
	clientErrorsOverall := middleware.RateLimit(s.limiter, "client_errors_all", 300, time.Hour, func(*http.Request) string { return "all" })
	clientErrorsPerSender := middleware.RateLimit(s.limiter, "client_errors", 20, time.Hour, perUser)
	aiLimit := middleware.RateLimit(s.limiter, "ai", limits.AIPerMinute, time.Minute, perUser)
	// Polish үзіліс сайын шақырылады: жеке шелек, генерация лимитін жемейді.
	polishLimit := middleware.RateLimit(s.limiter, "polish", limits.PolishPerMinute, time.Minute, perUser)
	// Дауыс жазбасы: өз шелегі, генерация мен polish лимитін жемейді.
	transcribeLimit := middleware.RateLimit(s.limiter, "transcribe", limits.TranscribePerMinute, time.Minute, perUser)
	// Өнім оқиғалары: өз шелегі, басқа сұраныстардың лимитін жемейді.
	eventsLimit := middleware.RateLimit(s.limiter, "events", limits.EventsPerMinute, time.Minute, perUser)
	// Шағымдар: сағатына бір қолданушыға шектеулі (өз шелегі).
	reportsLimit := middleware.RateLimit(s.limiter, "ai_reports", limits.ReportsPerHour, time.Hour, perUser)

	// --- аутентификация: пошта OTP (Resend), Google, Apple
	mux.Handle("POST /api/v1/auth/email/otp/request", otpRequest(http.HandlerFunc(s.handleEmailOTPRequest)))
	mux.Handle("POST /api/v1/auth/email/otp/verify", otpVerify(http.HandlerFunc(s.handleEmailOTPVerify)))
	mux.Handle("POST /api/v1/auth/google", generic(http.HandlerFunc(s.handleGoogleSignIn)))
	mux.Handle("POST /api/v1/auth/apple", generic(http.HandlerFunc(s.handleAppleSignIn)))

	// WhatsApp phone sign-in and compatibility for older e-mail clients.
	mux.Handle("POST /api/v1/auth/request-otp", otpRequest(http.HandlerFunc(s.handleRequestOTP)))
	mux.Handle("POST /api/v1/auth/verify-otp", otpVerify(http.HandlerFunc(s.handleVerifyOTP)))
	mux.Handle("POST /api/v1/auth/refresh", refreshLimit(http.HandlerFunc(s.handleRefresh)))
	mux.Handle("POST /api/v1/auth/logout", generic(http.HandlerFunc(s.handleLogout)))

	// --- профиль және қолданыс
	mux.Handle("GET /api/v1/me", s.requireUser(http.HandlerFunc(s.handleMe)))
	mux.Handle("PATCH /api/v1/me", s.requireUser(http.HandlerFunc(s.handleUpdateMe)))
	// Android alias: HttpURLConnection refuses PATCH outright, and a reflection
	// hack on a platform class is a worse thing to ship than one extra route.
	mux.Handle("POST /api/v1/me", s.requireUser(http.HandlerFunc(s.handleUpdateMe)))
	mux.Handle("GET /api/v1/me/usage", s.requireUser(http.HandlerFunc(s.handleUsage)))
	mux.Handle("GET /api/v1/me/subscription", s.requireUser(http.HandlerFunc(s.handleSubscription)))
	// Бонус, кредиттер және соңғы 50 журнал жазбасы.
	mux.Handle("GET /api/v1/me/credits", s.requireUser(http.HandlerFunc(s.handleCredits)))
	mux.Handle("GET /api/v1/me/devices", s.requireUser(http.HandlerFunc(s.handleListDevices)))
	mux.Handle("POST /api/v1/me/consents", s.requireUser(http.HandlerFunc(s.handleSaveLegalConsent)))
	// Келісімді кері қайтару: AI тоқтайды, тіркелгі қалады.
	mux.Handle("DELETE /api/v1/me/consents", s.requireUser(http.HandlerFunc(s.handleWithdrawLegalConsent)))
	// Тіркелгіні жою. POST — DELETE-ке дене жібере алмайтын клиенттер үшін, мағынасы бірдей.
	mux.Handle("DELETE /api/v1/me", s.requireUser(generic(http.HandlerFunc(s.handleDeleteAccount))))
	mux.Handle("POST /api/v1/me/delete", s.requireUser(generic(http.HandlerFunc(s.handleDeleteAccount))))
	// Қолданбасыз жою (/account/delete беті): поштаға код → код → жою.
	mux.Handle("POST /api/v1/account/delete/request", otpRequest(http.HandlerFunc(s.handleAccountDeletionRequest)))
	mux.Handle("POST /api/v1/account/delete/confirm", otpVerify(http.HandlerFunc(s.handleAccountDeletionConfirm)))
	// Поштасы жоқ тіркелгіге (телефонмен ашылған) пошта қосу — кейін сол поштамен кіру үшін.
	mux.Handle("POST /api/v1/me/email/otp/request", s.requireUser(otpRequest(http.HandlerFunc(s.handleLinkEmailRequest))))
	mux.Handle("POST /api/v1/me/email/otp/verify", s.requireUser(otpVerify(http.HandlerFunc(s.handleLinkEmailVerify))))
	mux.Handle("POST /api/v1/me/phone/otp/request", s.requireUser(otpRequest(http.HandlerFunc(s.handleLinkPhoneRequest))))
	mux.Handle("POST /api/v1/me/phone/otp/verify", s.requireUser(otpVerify(http.HandlerFunc(s.handleLinkPhoneVerify))))

	// The account AI context (docs/web-cabinet-ai-context.md §5.3). POST is the
	// same as PUT for clients whose HTTP stack cannot send PUT bodies.
	if s.aiContext != nil {
		mux.Handle("GET /api/v1/me/ai-context", s.requireUser(http.HandlerFunc(s.handleGetAIContext)))
		mux.Handle("PUT /api/v1/me/ai-context", s.requireUser(generic(http.HandlerFunc(s.handleSaveAIContext))))
		mux.Handle("POST /api/v1/me/ai-context", s.requireUser(generic(http.HandlerFunc(s.handleSaveAIContext))))
	}

	mux.Handle("GET /api/v1/me/pro-devices", s.requireUser(http.HandlerFunc(s.handleProDevices)))
	mux.Handle("DELETE /api/v1/me/pro-devices/{authorization_id}", s.requireUser(generic(http.HandlerFunc(s.handleRevokeProDevice))))

	// --- каталог
	mux.Handle("GET /api/v1/plans", sharedAddress(http.HandlerFunc(s.handlePlans)))
	mux.Handle("GET /api/v1/config", sharedAddress(http.HandlerFunc(s.handleConfig)))

	// --- құрылғылар (ескі build-тер) және орнатулар (push, метадерек)
	mux.Handle("POST /api/v1/devices", s.requireUser(http.HandlerFunc(s.handleRegisterDevice)))
	mux.Handle("DELETE /api/v1/devices/{id}", s.requireUser(http.HandlerFunc(s.handleDeleteDevice)))
	mux.Handle("POST /api/v1/installations",
		s.installationLimit(s.optionalUser(http.HandlerFunc(s.handleRegisterInstallation))))
	mux.Handle("POST /api/v1/installations/{installation_id}/detach",
		s.installationLimit(s.optionalUser(http.HandlerFunc(s.handleDetachInstallation))))
	// Пернетақта мен рұқсаттар диагностикасы (тек enum мен уақыт).
	mux.Handle("PUT /api/v1/installations/{installation_id}/diagnostics",
		s.installationLimit(s.optionalUser(http.HandlerFunc(s.handleInstallationDiagnostics))))
	if s.notifications != nil {
		inboxLimit := middleware.RateLimit(s.limiter, "notification_inbox", limits.GenericPerMinute, time.Minute, perUser)
		mux.Handle("GET /api/v1/me/notifications", s.requireUser(inboxLimit(http.HandlerFunc(s.handleInbox))))
		mux.Handle("GET /api/v1/me/notifications/{id}", s.requireUser(inboxLimit(http.HandlerFunc(s.handleInboxItem))))
		mux.Handle("POST /api/v1/me/notifications/{id}/read", s.requireUser(inboxLimit(http.HandlerFunc(s.handleInboxRead))))
		mux.Handle("POST /api/v1/me/notifications/read-all", s.requireUser(inboxLimit(http.HandlerFunc(s.handleInboxRead))))
	}
	mux.Handle("GET /api/v1/me/notification-preferences", s.requireUser(http.HandlerFunc(s.handleNotificationPreferences)))
	mux.Handle("PUT /api/v1/me/notification-preferences", s.requireUser(http.HandlerFunc(s.handleUpdateNotificationPreferences)))
	mux.Handle("POST /api/v1/notifications/opened",
		s.installationLimit(s.optionalUser(http.HandlerFunc(s.handleNotificationOpened))))
	// Critical app errors and crashes found on the next launch → log and Telegram alert.
	mux.Handle("POST /api/v1/client-errors", clientErrorsPerAddress(s.optionalUser(clientErrorsPerSender(clientErrorsOverall(http.HandlerFunc(s.handleClientError))))))

	// --- AI: мәтін OpenAI-ға тек ағымдағы шарттарға келісім болса кетеді.
	mux.Handle("POST /api/v1/ai/reply", s.requireUser(s.requireConsent(aiLimit(http.HandlerFunc(s.handleReply)))))
	// Нұсқау бойынша жаңа хабарлама («Create»). Сол квота, сол rate limit.
	mux.Handle("POST /api/v1/ai/compose", s.requireUser(s.requireConsent(aiLimit(http.HandlerFunc(s.handleCompose)))))
	if s.screenshots != nil {
		screenshotEstimateLimit := middleware.RateLimit(s.limiter, "screenshot_estimate", limits.AIPerMinute*3, time.Minute, perUser)
		mux.Handle("POST /api/v1/ai/screenshot/estimate", s.requireUser(s.requireConsent(screenshotEstimateLimit(http.HandlerFunc(s.handleScreenshotEstimate)))))
		mux.Handle("POST /api/v1/ai/screenshot/reply", s.requireUser(s.requireConsent(aiLimit(http.HandlerFunc(s.handleScreenshotReply)))))
	}
	// Нұсқауды түзету ұсынысы. Квотасыз; өшірулі болса 404 NOT_FOUND.
	mux.Handle("POST /api/v1/ai/polish", s.requireUser(s.requireConsent(polishLimit(http.HandlerFunc(s.handlePolish)))))
	// Пернетақтадағы дауыс → мәтін (multipart). Квотасыз; күндік шегі өзінікі; өшірулі болса 404.
	mux.Handle("POST /api/v1/ai/transcribe", s.requireUser(s.requireConsent(transcribeLimit(http.HandlerFunc(s.handleTranscribe)))))
	mux.Handle("GET /api/v1/ai/transcribe/realtime", s.requireUser(s.requireConsent(transcribeLimit(http.HandlerFunc(s.handleRealtimeTranscribe)))))
	// AI жауабына шағым. Келісімсіз де қабылданады: шағым OpenAI-ға кетпейді.
	mux.Handle("POST /api/v1/ai/reports", s.requireUser(reportsLimit(http.HandlerFunc(s.handleAIReport))))

	// --- өнім оқиғалары (тек қолданбадан; пернетақта ештеңе жібермейді)
	mux.Handle("POST /api/v1/analytics/events", s.requireUser(eventsLimit(http.HandlerFunc(s.handleProductEvents))))

	// --- қолдау чаты: оператормен хат алмасу (features.support_chat)
	s.registerSupport(mux, perUser)

	// --- жауап пакеттері мен pass: App Store / Google Play (features.iap_ios, features.iap_android)
	s.registerIAP(mux, perUser)

	// --- төлемдер (демо адаптер)
	mux.Handle("POST /api/v1/payments/checkout", s.requireUser(http.HandlerFunc(s.handleCheckout)))
	mux.Handle("POST /api/v1/payments/{id}/confirm", s.requireUser(http.HandlerFunc(s.handleConfirmPayment)))

	// --- ескі мобильді build-тер (өзгеріссіз жұмыс істейді)
	if s.cfg.Auth.LegacyEnabled {
		mux.Handle("POST /v1/auth/register", otpRequest(http.HandlerFunc(s.handleLegacyRegister)))
		mux.Handle("POST /v1/reply/generate", s.requireLegacy(aiLimit(http.HandlerFunc(s.handleLegacyGenerate))))
	}
}
