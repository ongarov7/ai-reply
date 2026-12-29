// Package web — көпшілік лендинг және сервер жағында рендерленетін әкімші панелі.
package web

import (
	"embed"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/admin"
	"github.com/aireply/ai-reply-back-end/internal/catalog"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/localization"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/payments"
	"github.com/aireply/ai-reply-back-end/internal/plans"
)

//go:embed templates/*.gohtml static/*
var assets embed.FS

// Server — веб қабаты.
type Server struct {
	marketing *marketing.Service
	cfg       config.Config
	admin     *admin.Service
	plans     *plans.Service
	payments  *payments.Service
	catalog   *catalog.Service
	notify    *notifications.Service
	bundle    *localization.Bundle
	limiter   *middleware.Limiter
	log       *slog.Logger
	templates map[string]*template.Template
	// adminVersion — әкімші скрипті мен стилінің хэші (?v=…): жаңа нұсқа кэштен алынбайды.
	adminVersion   string
	accountVersion string
	landingVersion string
}

// Deps — тәуелділіктер.
type Deps struct {
	Marketing *marketing.Service
	Config    config.Config
	Admin     *admin.Service
	Plans     *plans.Service
	// Payments — лендинг тариф сатылатын-сатылмайтынын осыдан біледі (nil — ештеңе сатылмайды).
	Payments      *payments.Service
	Catalog       *catalog.Service
	Notifications *notifications.Service
	Bundle        *localization.Bundle
	Limiter       *middleware.Limiter
	Log           *slog.Logger
}

// New — шаблондарды жинап, серверді құрады.
func New(d Deps) (*Server, error) {
	s := &Server{
		marketing: d.Marketing, cfg: d.Config, admin: d.Admin, plans: d.Plans, payments: d.Payments, catalog: d.Catalog, notify: d.Notifications,
		bundle: d.Bundle, limiter: d.Limiter, log: d.Log,
		templates: map[string]*template.Template{},
	}
	pages := map[string][]string{
		"giveaway":     {"templates/giveaway.gohtml"},
		"marketing":    {"templates/marketing.gohtml", "templates/downloads.gohtml"},
		"landing":      {"templates/public_layout.gohtml", "templates/landing.gohtml"},
		"app_info":     {"templates/public_layout.gohtml", "templates/app_info.gohtml"},
		"mac_info":     {"templates/public_layout.gohtml", "templates/mac_info.gohtml"},
		"windows_info": {"templates/public_layout.gohtml", "templates/windows_info.gohtml"},
		"legal":        {"templates/public_layout.gohtml", "templates/legal.gohtml"},
		// Қолдау және тіркелгіні жою — дүкендер сұрайтын көпшілік беттер.
		"support":        {"templates/public_layout.gohtml", "templates/support.gohtml"},
		"account_delete": {"templates/public_layout.gohtml", "templates/account_delete.gohtml"},
		"account":        {"templates/public_layout.gohtml", "templates/account.gohtml"},
		"admin_login":    {"templates/admin_login.gohtml"},
		"admin_app":      {"templates/admin_app.gohtml", "templates/downloads.gohtml"},
		// Интерактивті өнім симуляторы — бөлек қабық, әкімші панелін қозғамайды.
		"simulator_login": {"templates/simulator_login.gohtml"},
		"simulator_app":   {"templates/simulator_app.gohtml"},
	}
	for name, files := range pages {
		tpl, err := template.New(name).ParseFS(assets, files...)
		if err != nil {
			return nil, err
		}
		s.templates[name] = tpl
	}
	version, err := assetVersion("static/admin-app.js", "static/admin.css", "static/marketing.js", "static/marketing.css",
		"static/push-editor.js", "static/push-editor.css", "static/downloads.js", "static/downloads.css")
	if err != nil {
		return nil, err
	}
	s.adminVersion = version
	// The cabinet's scripts and stylesheet ship together: one version for all.
	s.accountVersion, err = assetVersion("static/account.js", "static/account.css", "static/cabinet.js", "static/cabinet-capture.js")
	if err != nil {
		return nil, err
	}
	s.landingVersion, err = assetVersion("static/landing.js", "static/landing.css")
	if err != nil {
		return nil, err
	}
	return s, nil
}

// Register — веб маршруттары.
func (s *Server) Register(mux *http.ServeMux) {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic("web: static assets missing: " + err.Error())
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServer(http.FS(static)))))

	mux.HandleFunc("GET /{$}", s.handleLanding)
	s.registerMarketing(mux)
	mux.HandleFunc("GET /app", s.handleAppInfo)
	mux.HandleFunc("GET /mac", s.handleMacInfo)
	mux.HandleFunc("GET /windows", s.handleWindowsInfo)
	mux.HandleFunc("GET /offer", s.handleTerms)
	mux.HandleFunc("GET /terms", s.handleTerms)
	mux.HandleFunc("GET /privacy", s.handlePrivacy)
	mux.HandleFunc("GET /support", s.handleSupport)
	mux.HandleFunc("GET /account/delete", s.handleAccountDelete)
	mux.HandleFunc("GET /account", s.handleAccount)
	mux.HandleFunc("GET /payment", s.handlePayment)
	mux.HandleFunc("GET /delete-account", s.handleDeleteAccountRedirect)

	ipKey := func(r *http.Request) string { return clientIP(r, s.cfg.App.TrustProxy) }
	loginLimit := middleware.RateLimit(s.limiter, "admin_login", s.cfg.Limits.AdminLoginPerHour, time.Hour, ipKey)

	mux.HandleFunc("GET /admin/login", s.handleLoginForm)
	mux.Handle("POST /admin/login", loginLimit(http.HandlerFunc(s.handleLogin)))
	mux.HandleFunc("POST /admin/logout", s.handleLogout)

	// Барлық /admin/* беті — бір Vue қосымшасы (деректер /api/v1/admin/* арқылы келеді).
	mux.Handle("GET /admin", s.guard(s.handleAdminApp))
	mux.Handle("GET /admin/{path...}", s.guard(s.handleAdminApp))

	// Интерактивті өнім симуляторы. Кіру — әкімші тіркелгісімен, сол шектеумен.
	// SIMULATOR_ENABLED=false (production әдепкісі) болса, маршруттар мүлде жоқ: 404.
	if !s.cfg.App.SimulatorEnabled {
		return
	}
	mux.HandleFunc("GET /simulator/login", s.handleSimulatorLoginForm)
	mux.Handle("POST /simulator/login", loginLimit(http.HandlerFunc(s.handleSimulatorLogin)))
	mux.HandleFunc("POST /simulator/logout", s.handleSimulatorLogout)
	mux.Handle("GET /simulator", s.simulatorGuard(s.handleSimulatorApp))
	mux.Handle("GET /simulator/{path...}", s.simulatorGuard(s.handleSimulatorApp))
}

func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		next.ServeHTTP(w, r)
	})
}

// baseView — барлық беттің ортақ деректері.
type baseView struct {
	T              func(string) string
	Locale         string
	Locales        []string
	Year           int
	ContactEmail   string
	BasePath       string
	AccountPage    bool
	AppInfoPage    bool
	CommercialPage bool
	AccountVersion string
	LandingVersion string
}

func (s *Server) base(locale string) baseView {
	return baseView{
		T:              s.bundle.Translator(locale),
		Locale:         locale,
		Locales:        domain.Locales,
		Year:           time.Now().Year(),
		ContactEmail:   s.cfg.App.ContactEmail(),
		BasePath:       s.basePath(),
		AccountVersion: s.accountVersion,
		LandingVersion: s.landingVersion,
	}
}

func (s *Server) render(w http.ResponseWriter, name, entry string, data any) {
	tpl, ok := s.templates[name]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tpl.ExecuteTemplate(w, entry, data); err != nil {
		s.log.Error("template render failed", "template", name, "error", err.Error())
	}
}

func (s *Server) basePath() string {
	u, err := url.Parse(s.cfg.App.PublicBaseURL)
	if err != nil {
		return ""
	}
	if strings.TrimRight(u.Path, "/") == "/sandbox" {
		return "/sandbox"
	}
	return ""
}
func (s *Server) appPath(path string) string { return s.basePath() + path }
func (s *Server) cookiePath() string {
	if s.basePath() == "" {
		return "/"
	}
	return s.basePath() + "/"
}
