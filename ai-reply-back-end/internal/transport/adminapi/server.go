// Package adminapi — әкімші панелінің JSON API-і (Vue қосымшасы осыны шақырады).
package adminapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/admin"
	"github.com/aireply/ai-reply-back-end/internal/aicontext"
	"github.com/aireply/ai-reply-back-end/internal/catalog"
	"github.com/aireply/ai-reply-back-end/internal/credits"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/downloads"
	"github.com/aireply/ai-reply-back-end/internal/iap"
	"github.com/aireply/ai-reply-back-end/internal/limits"
	"github.com/aireply/ai-reply-back-end/internal/logging"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/payments"
	"github.com/aireply/ai-reply-back-end/internal/payments/bcc"
	"github.com/aireply/ai-reply-back-end/internal/reports"
	"github.com/aireply/ai-reply-back-end/internal/repository"
	"github.com/aireply/ai-reply-back-end/internal/screenshot"
	"github.com/aireply/ai-reply-back-end/internal/support"
	"github.com/aireply/ai-reply-back-end/internal/traits"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
)

type ctxKey string

const (
	adminKey   ctxKey = "admin"
	sessionKey ctxKey = "session"
)

// Server — әкімші API.
type Server struct {
	downloads *downloads.Service
	marketing *marketing.Service
	cfg       config.Config
	admin     *admin.Service
	limits    *limits.Service
	notify    *notifications.Service
	payments  *payments.Service
	reports   *reports.Service
	credits   *credits.Service
	support   *support.Service
	iap       *iap.Service
	catalog   *catalog.Service
	bank      *bcc.CheckoutService
	context   *aicontext.Service
	shots     *screenshot.Service
	limiter   *middleware.Limiter
	log       *slog.Logger
}

// Deps — тәуелділіктер.
type Deps struct {
	Downloads     *downloads.Service
	Marketing     *marketing.Service
	Config        config.Config
	Admin         *admin.Service
	Limits        *limits.Service
	Notifications *notifications.Service
	// Payments — сатып алу ауыстырғышы мен төлем интеграциясының күйі.
	Payments *payments.Service
	// Reports — AI жауаптарына шағымдар (Шағымдар беті).
	Reports *reports.Service
	// Credits — сәлемдесу бонусының баптауы, қолмен берілетін кредиттер.
	Credits *credits.Service
	// Support — қолдау чаты (Қолдау беті).
	Support *support.Service
	// IAP — App Store / Google Play өнімдері мен сатып алулары («Покупки» беті).
	IAP     *iap.Service
	Catalog *catalog.Service
	Bank    *bcc.CheckoutService
	// AIContext — the account AI-context surcharge settings (Settings page).
	AIContext *aicontext.Service
	// Screenshots — the screenshot reply credit policy (Settings page).
	Screenshots *screenshot.Service
	// Limiter — науқан жіберу мен алдын ала санаудың әкімші шелектері (nil — өз шектегіші).
	Limiter *middleware.Limiter
	Log     *slog.Logger
}

// New — сервер.
func New(d Deps) *Server {
	limiter := d.Limiter
	if limiter == nil {
		limiter = middleware.NewLimiter()
	}
	return &Server{downloads: d.Downloads, marketing: d.Marketing, cfg: d.Config, admin: d.Admin, limits: d.Limits, notify: d.Notifications, payments: d.Payments,
		reports: d.Reports, credits: d.Credits, support: d.Support, iap: d.IAP, catalog: d.Catalog, bank: d.Bank,
		context: d.AIContext, shots: d.Screenshots, limiter: limiter, log: d.Log}
}

// Register — маршруттар.
func (s *Server) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/admin/session", s.marketingGuard(s.handleSession))
	mux.Handle("POST /api/v1/admin/locale", s.marketingGuard(s.handleSetLocale))
	mux.Handle("GET /api/v1/admin/dashboard", s.guard(s.handleDashboard))
	mux.Handle("GET /api/v1/admin/dashboard/purchases", s.guard(s.handleDashboardPurchases))
	mux.Handle("GET /api/v1/admin/users", s.guard(s.handleUsers))
	mux.Handle("GET /api/v1/admin/users/{id}", s.guard(s.handleUserDetail))
	mux.Handle("POST /api/v1/admin/users/{id}/status", s.guard(s.handleUserStatus))
	mux.Handle("POST /api/v1/admin/users/{id}/plan", s.guard(s.handleUserPlan))
	mux.Handle("POST /api/v1/admin/users/{id}/reset-quota", s.guard(s.handleResetQuota))
	mux.Handle("POST /api/v1/admin/users/{id}/revoke-sessions", s.guard(s.handleRevokeSessions))
	mux.Handle("GET /api/v1/admin/plans", s.guard(s.handlePlans))
	mux.Handle("POST /api/v1/admin/plans", s.guard(s.handlePlanCreate))
	mux.Handle("PATCH /api/v1/admin/plans/{id}", s.guard(s.handlePlanUpdate))
	mux.Handle("POST /api/v1/admin/plans/{id}/archive", s.guard(s.handlePlanArchive))
	mux.Handle("GET /api/v1/admin/audit", s.guard(s.handleAudit))
	mux.Handle("GET /api/v1/admin/settings", s.guard(s.handleSettings))
	mux.Handle("POST /api/v1/admin/settings/pricing", s.guard(s.handleSavePricing))
	mux.Handle("POST /api/v1/admin/settings/limits", s.guard(s.handleSaveLimits))
	mux.Handle("POST /api/v1/admin/settings/ai-context", s.guard(s.handleSaveAIContextPricing))
	if s.shots != nil {
		mux.Handle("POST /api/v1/admin/settings/screenshot", s.guard(s.handleSaveScreenshotPolicy))
	}
	mux.Handle("POST /api/v1/admin/settings/purchases", s.guard(s.handleSavePurchases))
	mux.Handle("GET /api/v1/admin/reports", s.guard(s.handleReports))
	mux.Handle("POST /api/v1/admin/reports/{id}/resolve", s.guard(s.handleResolveReport))
	s.registerNotifications(mux)
	s.registerCredits(mux)
	s.registerDiagnostics(mux)
	s.registerSupport(mux)
	s.registerIAP(mux)
	s.registerCatalog(mux)
	s.registerProDevices(mux)
	s.registerMarketers(mux)
	s.registerMarketing(mux)
}

// Existing and future administration routes require a full administrator by default.
func (s *Server) guard(next http.HandlerFunc) http.Handler {
	return s.roleGuard(next, false)
}

// marketingGuard explicitly shares a route with the restricted marketer role.
func (s *Server) marketingGuard(next http.HandlerFunc) http.Handler {
	return s.roleGuard(next, true)
}

func (s *Server) roleGuard(next http.HandlerFunc, allowMarketer bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(s.cfg.Admin.CookieName)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "Sign in required.", nil)
			return
		}
		adminUser, session, err := s.admin.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "Sign in required.", nil)
			return
		}
		if adminUser.Role != admin.AdminRole && !(allowMarketer && adminUser.Role == admin.MarketerRole) {
			httpx.Error(w, http.StatusForbidden, "FORBIDDEN", "Administrator access required.", nil)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(session.CSRFToken)) != 1 {
				httpx.Error(w, http.StatusForbidden, "CSRF_MISMATCH", "CSRF token mismatch.", nil)
				return
			}
		}
		ctx := context.WithValue(r.Context(), adminKey, adminUser)
		ctx = context.WithValue(ctx, sessionKey, session)
		next(w, r.WithContext(ctx))
	})
}

func adminFrom(ctx context.Context) domain.AdminUser {
	v, _ := ctx.Value(adminKey).(domain.AdminUser)
	return v
}

func sessionFrom(ctx context.Context) repository.AdminSession {
	v, _ := ctx.Value(sessionKey).(repository.AdminSession)
	return v
}

func (s *Server) ip(r *http.Request) string { return httpx.ClientIP(r, s.cfg.App.TrustProxy) }

// ---------------------------------------------------------------- session

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	adminUser := adminFrom(r.Context())
	response := map[string]any{
		"admin": map[string]any{
			"id": adminUser.ID, "email": adminUser.Email, "name": adminUser.Name,
			"role": adminUser.Role, "locale": adminUser.Locale,
		},
		"csrf":     sessionFrom(r.Context()).CSRFToken,
		"timezone": s.cfg.App.Timezone,
	}
	if adminUser.Role == admin.AdminRole {
		response["env"] = s.cfg.App.Env
		response["demo_mode"] = s.cfg.Auth.DemoMode
		response["payment_mode"] = s.cfg.Payments.Mode
	}
	httpx.JSON(w, http.StatusOK, response)
}

func (s *Server) handleSetLocale(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Locale string `json:"locale"`
	}
	if err := httpx.Decode(w, r, 1024, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := s.admin.SetLocale(r.Context(), adminFrom(r.Context()).ID, body.Locale); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"locale": domain.NormalizeLocale(body.Locale)})
}

// ---------------------------------------------------------------- dashboard

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	rng := admin.ParseRange(query.Get("range"), query.Get("from"), query.Get("to"),
		s.cfg.App.Location(), s.admin.Now())

	dashboard, err := s.admin.Dashboard(r.Context(), rng)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	offerPrices, err := s.currentOfferPrices(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	locale := adminFrom(r.Context()).Locale
	httpx.JSON(w, http.StatusOK, map[string]any{
		"range": map[string]string{
			"key":  dashboard.Range.Key,
			"from": dashboard.Range.From.In(s.cfg.App.Location()).Format("2006-01-02"),
			"to":   dashboard.Range.To.In(s.cfg.App.Location()).Format("2006-01-02"),
		},
		"purchase_breakdown":          purchaseBreakdownDTO(dashboard.PurchaseBreakdown, locale),
		"all_time_purchase_breakdown": purchaseBreakdownDTO(dashboard.AllTimePurchaseBreakdown, locale),
		"offer_prices":                offerPrices,
		"stats": map[string]any{
			"total_users": dashboard.Stats.TotalUsers, "new_today": dashboard.Stats.NewUsersToday,
			"new_month": dashboard.Stats.NewUsersMonth, "active_30d": dashboard.Stats.ActiveUsers30d,
			"paid_users": dashboard.Stats.PaidUsers, "free_users": dashboard.Stats.FreeUsers,
			"purchases_range": dashboard.Purchases.Purchases, "buyers_range": dashboard.Purchases.Buyers,
			"requests_today": dashboard.Stats.RequestsToday, "requests_range": dashboard.Stats.RequestsMonth,
			"input_tokens": dashboard.Stats.InputTokens, "output_tokens": dashboard.Stats.OutputTokens,
			"total_tokens": dashboard.Stats.TotalTokens, "cost_usd": dashboard.CostUSD,
			"succeeded": dashboard.Stats.Succeeded, "failed": dashboard.Stats.Failed,
			// Limit refusals: not failed generations (they never reach the provider).
			"refused":        dashboard.Stats.Refused,
			"avg_latency_ms": dashboard.Stats.AvgLatencyMS,
			"ios_users":      dashboard.Stats.IOSUsers, "android_users": dashboard.Stats.AndroidUsers,
		},
		"series": map[string]any{
			"registrations": dashboard.Registrations,
			"generations":   dashboard.Generations,
			"tokens":        dashboard.Tokens,
			"cost":          dashboard.Cost,
			"active_users":  dashboard.ActiveUsers,
			"plan_mix":      dashboard.PlanMix,
			"platform_mix":  dashboard.PlatformMix,
			"errors":        dashboard.Errors,
			"app_versions":  dashboard.AppVersions,
			"top_cost":      dashboard.TopCost,
			// Onboarding and settings events by name (counts only).
			"product_events": dashboard.ProductEvents,
		},
	})
}

// ---------------------------------------------------------------- users

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := 25
	if v, err := strconv.Atoi(query.Get("limit")); err == nil && v > 0 && v <= 100 {
		limit = v
	}
	page := 1
	if v, err := strconv.Atoi(query.Get("page")); err == nil && v > 1 {
		page = v
	}
	filter := repository.UserFilter{
		Search:   traits.Clamp(query.Get("q"), 80),
		Status:   query.Get("status"),
		Platform: query.Get("platform"),
		PlanID:   query.Get("plan"),
		Page:     traits.NewPage(limit, (page-1)*limit),
		SortBy:   query.Get("sort"),
		SortDesc: query.Get("dir") != "asc",
	}

	rows, total, err := s.admin.Users(r.Context(), filter)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	loc := s.cfg.App.Location()
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := map[string]any{
			"id":           row.User.ID,
			"identifier":   maskIdentifier(row.User),
			"plan_code":    row.PlanCode,
			"sub_status":   row.SubStatus,
			"used_today":   row.UsedToday,
			"daily_limit":  row.DailyLimit,
			"unlimited":    row.Unlimited,
			"tokens_month": row.TokensMonth,
			"platform":     row.User.Platform,
			"app_version":  row.User.AppVersion,
			"locale":       row.User.Locale,
			"created_at":   row.User.CreatedAt.In(loc).Format("2006-01-02 15:04"),
			"last_active":  optionalTime(row.User.LastActiveAt, loc),
			"status":       row.User.Status,
			// The plan's day (monthly cap included) plus pass, welcome bonus and credits.
			"remaining_total": row.RemainingTotal,
		}
		out = append(out, item)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"users": out, "total": total, "page": page, "limit": limit,
	})
}

func (s *Server) handleUserDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := s.admin.UserDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	loc := s.cfg.App.Location()
	locale := adminFrom(r.Context()).Locale

	events := make([]map[string]any, 0, len(detail.Events))
	for _, e := range detail.Events {
		events = append(events, map[string]any{
			"at": e.CreatedAt.In(loc).Format("2006-01-02 15:04"), "status": e.Status,
			"error_code": e.ErrorCode, "model": e.Model,
			"input_tokens": e.InputTokens, "output_tokens": e.OutputTokens,
			"cost_usd": float64(e.CostMicros) / 1_000_000, "latency_ms": e.LatencyMS,
			"platform": e.Platform, "language": e.Language,
			// Only flags: the privacy guard keeps words like "reply" out of this payload.
			"compose":    e.Mode == "compose",
			"polish":     e.Mode == "polish",
			"transcribe": e.Mode == "transcribe",
		})
	}
	devices := make([]map[string]any, 0, len(detail.Devices))
	for _, d := range detail.Devices {
		devices = append(devices, map[string]any{
			"id": d.ID, "platform": d.Platform, "app_version": d.AppVersion,
			"os_version": d.OSVersion, "push_enabled": d.PushOn,
			"last_seen": d.LastSeenAt.In(loc).Format("2006-01-02 15:04"),
		})
	}
	payments := make([]map[string]any, 0, len(detail.Payments))
	for _, p := range detail.Payments {
		payments = append(payments, map[string]any{
			"at":     p.CreatedAt.In(loc).Format("2006-01-02 15:04"),
			"amount": traits.FormatMoney(p.Amount, p.Currency), "status": p.Status,
			"provider": p.Provider,
		})
	}
	sessions := make([]map[string]any, 0, len(detail.Sessions))
	for _, session := range detail.Sessions {
		sessions = append(sessions, map[string]any{
			"id": session.ID, "device_id": session.DeviceID,
			"issued_at":  session.IssuedAt.In(loc).Format("2006-01-02 15:04"),
			"expires_at": session.ExpiresAt.In(loc).Format("2006-01-02 15:04"),
		})
	}

	subscription := subscriptionState(detail, s.admin.Now(), loc)
	grants := make([]map[string]any, 0, len(detail.Grants))
	for _, g := range detail.Grants {
		grants = append(grants, s.grantDTO(g))
	}
	purchases := make([]map[string]any, 0)
	if s.iap != nil {
		list, err := s.iap.UserPurchases(r.Context(), detail.User.ID, userPurchaseRows)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, p := range list {
			purchases = append(purchases, s.userPurchaseDTO(p))
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id": detail.User.ID, "identifier": maskIdentifier(detail.User),
			"status": detail.User.Status, "locale": detail.User.Locale,
			"platform": detail.User.Platform, "app_version": detail.User.AppVersion,
			"os_version":         detail.User.OSVersion,
			"preferred_language": detail.User.PreferredLanguage,
			"created_at":         detail.User.CreatedAt.In(loc).Format("2006-01-02 15:04"),
			"last_active":        optionalTime(detail.User.LastActiveAt, loc),
		},
		"profile": map[string]any{
			"role": detail.Profile.Role, "tone": detail.Profile.PreferredTone,
			"onboarding_completed": detail.Profile.OnboardingCompleted,
			"has_business":         detail.Profile.BusinessOffering != "" || detail.Profile.BusinessSummary != "",
		},
		"entitlement": map[string]any{
			"plan_id": detail.Entitlement.Plan.ID, "plan_code": detail.Entitlement.Plan.Code,
			"plan_name":   detail.Entitlement.Plan.LocalizedName(locale),
			"daily_limit": detail.Entitlement.DailyLimit, "used_today": detail.Entitlement.UsedToday,
			"monthly_limit": detail.Entitlement.MonthlyLimit, "used_month": detail.Entitlement.UsedMonth,
			"resets_at": detail.Entitlement.ResetsAt.In(loc).Format("2006-01-02 15:04"),
		},
		"subscription": subscription,
		"balances":     s.balancesPayload(detail.Entitlement),
		"grants":       grants,
		"ledger":       s.ledgerPayload(detail.Ledger),
		// App Store / Google Play purchases of the account, newest first.
		"iap_purchases": purchases,
		"events":        events,
		"devices":       devices,
		"payments":      payments,
		"sessions":      sessions,
	})
}

// subscriptionState — жазылымның шын күйі: жарамды жазылым, болмаса соңғы жазба
// (мерзімі өткені «expired»), мүлде жоқ болса «none».
//
// A lapsed paid plan used to show as "active": the person is on the free plan
// then, and the admin must see that the subscription ended.
func subscriptionState(detail admin.UserDetail, now time.Time, loc *time.Location) map[string]any {
	sub := detail.Entitlement.Subscription
	usable := sub != nil
	if sub == nil && len(detail.Subscriptions) > 0 {
		latest := detail.Subscriptions[0] // newest first
		sub = &latest
	}
	if sub == nil {
		return map[string]any{"status": "none", "usable": false}
	}
	status := sub.Status
	if !usable && (status == domain.SubActive || status == domain.SubTrial) && sub.ExpiresAt != nil && now.After(*sub.ExpiresAt) {
		status = domain.SubExpired
	}
	out := map[string]any{
		"status": status, "source": sub.Source, "usable": usable,
		"started_at": sub.StartedAt.In(loc).Format("2006-01-02"),
	}
	if sub.ExpiresAt != nil {
		out["expires_at"] = sub.ExpiresAt.In(loc).Format("2006-01-02")
	}
	return out
}

func (s *Server) handleUserStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	if err := httpx.Decode(w, r, 1024, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := s.admin.SetUserStatus(r.Context(), adminFrom(r.Context()), s.ip(r),
		r.PathValue("id"), body.Status); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUserPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID    string `json:"plan_id"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	var expires *time.Time
	if raw := strings.TrimSpace(body.ExpiresAt); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, s.cfg.App.Location())
		if err != nil {
			httpx.Fail(w, domain.ErrInvalidRequest)
			return
		}
		end := parsed.Add(24*time.Hour - time.Second).UTC()
		expires = &end
	}
	if err := s.admin.AssignPlan(r.Context(), adminFrom(r.Context()), s.ip(r),
		r.PathValue("id"), body.PlanID, expires); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleResetQuota(w http.ResponseWriter, r *http.Request) {
	if err := s.admin.ResetDailyQuota(r.Context(), adminFrom(r.Context()), s.ip(r), r.PathValue("id")); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRevokeSessions(w http.ResponseWriter, r *http.Request) {
	if err := s.admin.RevokeSessions(r.Context(), adminFrom(r.Context()), s.ip(r), r.PathValue("id")); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func maskIdentifier(u domain.User) string {
	if u.Phone != "" {
		return traits.MaskIdentifier(u.Phone)
	}
	if u.Email != "" {
		return traits.MaskIdentifier(u.Email)
	}
	if u.LegacyClient != "" {
		return "legacy:" + u.LegacyClient[:8]
	}
	return u.ID[:8]
}

func optionalTime(t *time.Time, loc *time.Location) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

// statusClientClosedRequest records a disconnected client in the access log.
const statusClientClosedRequest = 499

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() == context.Canceled && errors.Is(err, context.Canceled) {
		w.WriteHeader(statusClientClosedRequest)
		return
	}
	logging.FromContext(r.Context(), s.log).Error("admin api failed", "error", err.Error())
	httpx.Error(w, http.StatusInternalServerError, httpx.CodeInternal, "Something went wrong.", nil)
}
