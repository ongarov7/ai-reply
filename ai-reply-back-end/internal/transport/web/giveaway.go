package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/marketing"
)

type giveawayView struct {
	marketing.Page
	BasePath, PublicURL, Version string
	AppStore, GooglePlay         string
	Preview, Mobile, Festive     bool
	EnrollmentOpen               bool
	Stages                       []giveawayStage
	Winners                      map[int]int64
	Next                         int
}

// Keep currency symbols with the amounts when the text wraps. Render all
// editor-provided text through html/template, including custom headlines.
func (v giveawayView) Headline() []string {
	return strings.Split(v.Title, "1 000 000 ₸")
}

func (v giveawayView) Lead() []string {
	return strings.Split(v.Description, "100 000 ₸")
}

type giveawayStage struct {
	Number int
	Date   time.Time
}

// Use the organizer's cutoffs for both the display dates and their ISO values.
func giveawayStages() []giveawayStage {
	stages := make([]giveawayStage, 10)
	for i := range stages {
		stages[i] = giveawayStage{Number: i + 1, Date: marketing.Draw(i + 1)}
	}
	return stages
}

// get.ai-reply.kz opens a store on mobile and returns desktop visitors to
// the main website. On desktop give visitors both store links on this page.
func giveawayMobile(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	for _, name := range []string{"iphone", "ipad", "ipod", "android", "fbios", "fb4a"} {
		if strings.Contains(ua, name) {
			return true
		}
	}
	if strings.Contains(ua, "macintosh") && strings.Contains(ua, "mobile") {
		return true
	}
	switch strings.ToLower(strings.Trim(strings.TrimSpace(r.Header.Get("Sec-CH-UA-Platform")), `"`)) {
	case "ios", "ipados", "android":
		return true
	}
	return false
}

func (s *Server) renderGiveaway(w http.ResponseWriter, r *http.Request, preview bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.marketing == nil {
		http.NotFound(w, r)
		return
	}
	page, err := s.marketing.Page(r.Context())
	if err != nil {
		s.log.Error("load giveaway page", "error", err)
		http.Error(w, "Страница временно недоступна", http.StatusServiceUnavailable)
		return
	}
	if !preview && !page.Published {
		http.NotFound(w, r)
		return
	}
	if preview {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	// Defaults match the two destinations in ai-reply-target/redirect.tmpl.
	apple, play := s.cfg.App.AppStoreURL, s.cfg.App.PlayStoreURL
	if apple == "" {
		apple = "https://apps.apple.com/kz/app/ai-reply/id6818570150"
	}
	if play == "" {
		play = "https://play.google.com/store/apps/details?id=kz.yerek.aireply"
	}
	winners, err := s.marketing.Winners(r.Context())
	if err != nil {
		http.Error(w, "Страница временно недоступна", http.StatusServiceUnavailable)
		return
	}
	now := time.Now()
	next := 0
	for i := 1; i <= 10; i++ {
		if now.Before(marketing.Draw(i).AddDate(0, 0, 1)) && winners[i] == 0 {
			next = i
			break
		}
	}
	version, _ := assetVersion("static/giveaway.css")
	s.render(w, "giveaway", "giveaway", giveawayView{
		Page: page, BasePath: s.basePath(), Version: version,
		PublicURL: strings.TrimRight(s.cfg.App.PublicBaseURL, "/"),
		AppStore:  apple, GooglePlay: play, Mobile: giveawayMobile(r),
		Preview: preview, Stages: giveawayStages(), Winners: winners, Next: next,
		Festive:        page.VideoURL == "" && page.ImageURL == marketing.DefaultImage,
		EnrollmentOpen: marketing.EnrollmentOpen(time.Now()),
	})
}
