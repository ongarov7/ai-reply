package web

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/admin"
)

func (s *Server) registerMarketing(mux *http.ServeMux) {
	mux.Handle("GET /admin/marketing", s.marketingGuard(s.handleMarketing))
	mux.Handle("GET /admin/marketing/{path...}", s.marketingGuard(s.handleMarketing))
	if s.marketing == nil {
		return
	}
	mux.Handle("GET /admin/marketing/preview", s.marketingGuard(func(w http.ResponseWriter, r *http.Request) { s.renderGiveaway(w, r, true) }))
	mux.HandleFunc("GET /giveaway", func(w http.ResponseWriter, r *http.Request) { s.renderGiveaway(w, r, false) })
	mux.HandleFunc("GET /marketing/media/{file}", func(w http.ResponseWriter, r *http.Request) {
		private := false
		if c, err := r.Cookie(s.cfg.Admin.CookieName); err == nil && s.admin != nil {
			a, _, err := s.admin.Authenticate(r.Context(), c.Value)
			private = err == nil && (a.Role == admin.AdminRole || a.Role == admin.MarketerRole)
		}
		data, mime, err := s.marketing.Media(r.Context(), "/marketing/media/"+r.PathValue("file"), private)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})
}

func (s *Server) handleMarketing(w http.ResponseWriter, r *http.Request) {
	a := adminFrom(r.Context())
	downloads := s.admin.CanViewDownloads(a)
	raw, err := json.Marshal(map[string]any{"name": a.Name, "email": a.Email, "admin": a.Role == admin.AdminRole,
		"push_policy": s.pushPolicy(),
		"downloads":   downloads,
		"base":        s.basePath(), "csrf": sessionFrom(r.Context()).CSRFToken, "sandbox": !s.cfg.App.IsProduction() || s.basePath() != ""})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, "marketing", "marketing", appView{Downloads: downloads, BasePath: s.basePath(), Version: s.adminVersion, Boot: template.JS(raw)})
}
