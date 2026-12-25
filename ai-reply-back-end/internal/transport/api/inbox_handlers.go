package api

import (
	"net/http"
	"strconv"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
)

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	q := r.URL.Query()
	limit := 20
	if values, ok := q["limit"]; ok {
		n, err := strconv.Atoi(q.Get("limit"))
		if len(values) != 1 || err != nil {
			httpx.Fail(w, domain.InvalidField("limit", "1-100"))
			return
		}
		limit = n
	}
	if values, ok := q["cursor"]; ok && (len(values) != 1 || values[0] == "") {
		httpx.Fail(w, domain.InvalidField("cursor", "invalid"))
		return
	}
	page, err := s.notifications.Inbox(r.Context(), user.ID, q.Get("cursor"), limit)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

func (s *Server) handleInboxItem(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	item, err := s.notifications.InboxItem(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, item)
}

func (s *Server) handleInboxRead(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	id := r.PathValue("id")
	through := id == ""
	if through {
		var body struct {
			ThroughID string `json:"through_id"`
		}
		if err := httpx.Decode(w, r, 1024, &body); err != nil {
			httpx.Fail(w, err)
			return
		}
		id = body.ThroughID
	}
	count, err := s.notifications.ReadInbox(r.Context(), user.ID, id, through)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"unread_count": count})
}
