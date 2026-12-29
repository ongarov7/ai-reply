package adminapi

import (
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/admin"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/traits"
	"github.com/aireply/ai-reply-back-end/internal/transport/httpx"
)

// Marketing is a separate, opt-in-only surface. Do not reuse the broader
// administrator DTOs here: they contain recipient samples and staff addresses.
func (s *Server) registerMarketing(mux *http.ServeMux) {
	route := func(method, path string, h http.HandlerFunc) {
		mux.Handle(method+" /api/v1/admin/marketing"+path, s.marketingGuard(h))
	}
	if s.downloads != nil {
		route("GET", "/downloads", s.marketingDownloads)
	}
	route("GET", "/campaigns", s.marketingCampaigns)
	route("POST", "/preview", s.marketingPreview)
	route("POST", "/campaigns", s.marketingCreate)
	route("POST", "/test", s.marketingCreate)
	for _, action := range []string{"send", "schedule", "cancel"} {
		route("POST", "/campaigns/{id}/"+action, s.marketingAction)
	}
	if s.marketing != nil {
		route("GET", "/page", s.marketingPage)
		route("POST", "/page", s.marketingPage)
		route("POST", "/media", s.marketingUpload)
		route("GET", "/participants", s.marketingParticipants)
		route("POST", "/winner", s.marketingWinner)
	}
}

func (s *Server) marketingDownloads(w http.ResponseWriter, r *http.Request) {
	actor := adminFrom(r.Context())
	if !s.admin.CanViewDownloads(actor) {
		httpx.Error(w, http.StatusForbidden, "FORBIDDEN", "Download statistics access required.", nil)
		return
	}
	if !s.allow(w, "marketing_downloads:"+actor.ID, 30, time.Minute, "Too many requests.") {
		return
	}
	data, err := s.downloads.Dashboard(r.Context(), s.admin.Now())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, data)
}

// Only the non-identifying selectors can enter preview and send.
type marketingAudience struct {
	Giveaway  bool     `json:"giveaway"`
	Pro       string   `json:"pro"`
	Platforms []string `json:"platforms"`
	Languages []string `json:"languages"`
}

func (f marketingAudience) filter() domain.AudienceFilter {
	return domain.AudienceFilter{Giveaway: f.Giveaway, Pro: f.Pro, Platforms: f.Platforms, Languages: f.Languages}
}
func (s *Server) marketingPreview(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, "admin_audience_preview:"+adminFrom(r.Context()).ID, previewsPerMinute, time.Minute, "Too many previews.") {
		return
	}
	var f marketingAudience
	if err := httpx.Decode(w, r, 4096, &f); err != nil {
		httpx.Fail(w, err)
		return
	}
	p, _, err := s.notify.Preview(r.Context(), f.filter(), domain.CategoryMarketing)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"users": p.Users, "devices": p.Devices, "ios": p.IOS, "android": p.Android, "by_language": p.ByLanguage})
}

func marketingDTO(v notifications.CampaignView) map[string]any {
	c := v.Campaign
	return map[string]any{"id": c.ID, "name": c.Name, "text": c.Content, "fallback": c.FallbackLocale, "link": c.Link, "button": c.Data["button"],
		"audience": marketingAudience{Giveaway: c.Audience.Giveaway, Pro: c.Audience.Pro, Platforms: c.Audience.Platforms, Languages: c.Audience.Languages},
		"status":   c.Status, "stats": v.Stats, "schedule": v.Schedule, "recipients": c.RecipientCount,
		"created": c.CreatedAt, "queued": c.QueuedAt, "image": c.Data["marketing_image"] != ""}
}

func (s *Server) marketingCampaigns(w http.ResponseWriter, r *http.Request) {
	page, limit := pageParams(r, 20)
	list, total, err := s.notify.MarketingCampaigns(r.Context(), r.URL.Query().Get("status"), traits.NewPage(limit, (page-1)*limit))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		out = append(out, marketingDTO(v))
	}
	st := s.notify.Status()
	httpx.JSON(w, 200, map[string]any{"campaigns": out, "total": total, "ready": s.notify.Ready(), "worker": st.Worker})
}

var marketingKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,64}$`)

func (s *Server) marketingCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Title, Body map[string]string
		Fallback    string            `json:"fallback"`
		Audience    marketingAudience `json:"audience"`
		Link        string            `json:"link"`
		Button      string            `json:"button"`
		Image       bool              `json:"image"`
	}
	if err := httpx.Decode(w, r, 32768, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	a := adminFrom(r.Context())
	key := r.Header.Get("Idempotency-Key")
	if !marketingKey.MatchString(key) {
		httpx.Fail(w, domain.InvalidField("idempotency_key", "invalid"))
		return
	}
	in := notifications.CampaignInput{Name: body.Name, Category: domain.CategoryMarketing, FallbackLocale: body.Fallback, Title: body.Title, Body: body.Body, Link: body.Link, Button: body.Button, Audience: body.Audience.filter()}
	if body.Image {
		in.Audience.Giveaway = true
		// This fixed, pre-optimised banner is shipped with the website. No tracking URLs.
		in.Data = map[string]string{"marketing_image": strings.TrimRight(s.cfg.App.PublicBaseURL, "/") + marketing.DefaultImage}
	}
	test := strings.HasSuffix(r.URL.Path, "/test")
	prefix := "mkt:"
	if test {
		// The only named audience is the operator's own app account. An empty
		// address must never fall back to a broadcast.
		if strings.TrimSpace(a.Email) == "" {
			httpx.Fail(w, domain.ErrUnauthorized)
			return
		}
		in.Audience = domain.AudienceFilter{Emails: []string{a.Email}, Giveaway: in.Audience.Giveaway}
		in.Name = "Тест · " + in.Name
		prefix = "test:"
		if !s.allow(w, "marketing_test:"+a.ID, 12, time.Hour, "Too many tests.") {
			return
		}
	} else if !s.allow(w, "marketing_create:"+a.ID, 120, time.Hour, "Too many drafts.") {
		return
	}
	result, err := s.notify.CreateCampaign(r.Context(), a.ID, in, prefix+a.ID+":"+key, test)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	c := result.Campaign
	if result.Created {
		s.admin.Audit(r.Context(), a, s.ip(r), "campaign.create", "notification_campaign", c.ID, map[string]any{"category": c.Category, "audience": auditAudience(c.Audience), "test": test})
	}
	if result.Queued {
		s.auditSend(r, a, c)
	}
	httpx.JSON(w, 200, map[string]any{"id": c.ID, "status": c.Status, "devices": c.DeviceCount})
}

func (s *Server) marketingAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm    bool      `json:"confirm"`
		At         time.Time `json:"at"`
		DailyUntil string    `json:"daily_until"`
	}
	if err := httpx.Decode(w, r, 2048, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	if !body.Confirm {
		httpx.Fail(w, domain.InvalidField("confirm", "required"))
		return
	}
	a := adminFrom(r.Context())
	v, err := s.notify.Campaign(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	c := v.Campaign
	if c.Category != domain.CategoryMarketing || c.NotificationType != domain.TypeCampaign || c.Audience.Specific() || !strings.HasPrefix(c.IdempotencyKey, "mkt:") {
		httpx.Fail(w, domain.ErrNotFound)
		return
	}
	if c.Status == domain.CampaignDraft && !strings.HasSuffix(r.URL.Path, "/cancel") && !s.allowSend(w, a) {
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/cancel"):
		_, changed, e := s.notify.CancelCampaign(r.Context(), c.ID)
		err = e
		if changed {
			s.admin.Audit(r.Context(), a, s.ip(r), "campaign.cancel", "notification_campaign", c.ID, map[string]any{"previous_status": c.Status})
		}
	case strings.HasSuffix(r.URL.Path, "/schedule"):
		_, changed, e := s.notify.ScheduleCampaign(r.Context(), c.ID, body.At, body.DailyUntil, a.ID)
		err = e
		if changed {
			s.admin.Audit(r.Context(), a, s.ip(r), "campaign.schedule", "notification_campaign", c.ID, map[string]any{"at": body.At, "daily_until": body.DailyUntil})
		}
	default:
		if c.Status == domain.CampaignScheduled {
			httpx.Fail(w, domain.ErrConflict)
			return
		}
		result, e := s.notify.SendCampaign(r.Context(), c.ID)
		err = e
		if result.Queued {
			s.auditSend(r, a, result.Campaign)
		}
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	v, err = s.notify.Campaign(r.Context(), c.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, 200, marketingDTO(v))
}

func (s *Server) marketingPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var p marketing.Page
		if err := httpx.Decode(w, r, 8192, &p); err != nil {
			httpx.Fail(w, err)
			return
		}
		if err := s.marketing.Save(r.Context(), p); err != nil {
			httpx.Fail(w, err)
			return
		}
		s.admin.Audit(r.Context(), adminFrom(r.Context()), s.ip(r), "marketing.page", "page", "giveaway", map[string]any{"published": p.Published, "revision": p.Revision + 1})
	}
	p, err := s.marketing.Page(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, 200, p)
}
func (s *Server) marketingUpload(w http.ResponseWriter, r *http.Request) {
	a := adminFrom(r.Context())
	if !s.allow(w, "marketing_media:"+a.ID, 30, time.Hour, "Too many uploads.") {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, marketing.MaxUpload))
	if err != nil {
		httpx.Fail(w, domain.InvalidField("media", "size"))
		return
	}
	path, err := s.marketing.Upload(r.Context(), a.ID, data)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	s.admin.Audit(r.Context(), a, s.ip(r), "marketing.upload", "media", path, map[string]any{"bytes": len(data)})
	httpx.JSON(w, 201, map[string]string{"url": path})
}

func (s *Server) marketingParticipants(w http.ResponseWriter, r *http.Request) {
	stage, _ := strconv.Atoi(r.URL.Query().Get("stage"))
	rows, err := s.marketing.Candidates(r.Context(), stage, s.admin.Now())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	winners, err := s.marketing.Winners(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	data := map[string]any{"numbers": rows, "winner": winners[stage], "can_record": !s.admin.Now().Before(marketing.Draw(stage))}
	if winners[stage] != 0 && adminFrom(r.Context()).Role == admin.AdminRole {
		id, err := s.marketing.WinnerAccount(r.Context(), stage, winners[stage])
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		data["winner_account"] = id
	}
	httpx.JSON(w, 200, data)
}

func (s *Server) marketingWinner(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Stage    int   `json:"stage"`
		Previous int64 `json:"previous"`
		Number   int64 `json:"number"`
		Confirm  bool  `json:"confirm"`
	}
	if err := httpx.Decode(w, r, 1024, &body); err != nil {
		httpx.Fail(w, err)
		return
	}
	if !body.Confirm {
		httpx.Fail(w, domain.ErrInvalidRequest)
		return
	}
	if err := s.marketing.SetWinner(r.Context(), body.Stage, body.Previous, body.Number, s.admin.Now()); err != nil {
		httpx.Fail(w, err)
		return
	}
	s.admin.Audit(r.Context(), adminFrom(r.Context()), s.ip(r), "marketing.result", "giveaway", strconv.Itoa(body.Stage), map[string]any{"previous": body.Previous, "number": body.Number})
	httpx.JSON(w, 200, map[string]bool{"ok": true})
}
