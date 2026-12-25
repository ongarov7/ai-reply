package api

import (
	"net/http"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
)

func (a *webAccount) giveaway(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	accept := r.Method == http.MethodPost
	if accept {
		var body struct {
			ID       string `json:"expected_user_id"`
			Accepted bool   `json:"accepted"`
			Push     *bool  `json:"push"`
			Version  string `json:"version"`
		}
		if err := httpx.Decode(w, r, 2048, &body); err != nil {
			httpx.Fail(w, err)
			return
		}
		if body.ID != user.ID || body.Accepted == (body.Push != nil) || body.Version != marketing.Version {
			httpx.Fail(w, domain.ErrConflict)
			return
		}
		if body.Push != nil {
			if err := a.s.marketing.SetGiveawayPush(r.Context(), user.ID, *body.Push, time.Now()); err != nil {
				httpx.Fail(w, err)
				return
			}
			accept = false
		}
	}
	state, err := a.s.marketing.Consent(r.Context(), user.ID, accept, time.Now())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, 200, state)
}
