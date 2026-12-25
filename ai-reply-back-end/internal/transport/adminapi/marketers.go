package adminapi

import (
	"net/http"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
)

// Only a full administrator can manage the accounts used for marketing.
func (s *Server) registerMarketers(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/admin/marketers", s.guard(s.handleMarketers))
	mux.Handle("POST /api/v1/admin/marketers", s.guard(s.handleCreateMarketer))
	mux.Handle("POST /api/v1/admin/marketers/{id}/password", s.guard(s.handleResetMarketerPassword))
	mux.Handle("POST /api/v1/admin/marketers/{id}/status", s.guard(s.handleSetMarketerStatus))
}

func (s *Server) handleMarketers(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.admin.Marketers(r.Context(), adminFrom(r.Context()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(accounts))
	for _, account := range accounts {
		out = append(out, map[string]any{
			"id": account.ID, "email": account.Email, "name": account.Name,
			"is_active": account.IsActive, "created_at": account.CreatedAt, "last_login_at": account.LastLoginAt,
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"marketers": out})
}

func (s *Server) handleCreateMarketer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(w, r, 4096, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	id, err := s.admin.CreateMarketer(r.Context(), adminFrom(r.Context()), s.ip(r), body.Email, body.Name, body.Password)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (s *Server) handleResetMarketerPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := s.admin.ResetMarketerPassword(r.Context(), adminFrom(r.Context()), s.ip(r), r.PathValue("id"), body.Password); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSetMarketerStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Active *bool `json:"is_active"`
	}
	if err := httpx.Decode(w, r, 256, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	if body.Active == nil {
		httpx.Fail(w, domain.InvalidField("is_active", "required"))
		return
	}
	if err := s.admin.SetMarketerStatus(r.Context(), adminFrom(r.Context()), s.ip(r), r.PathValue("id"), *body.Active); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
