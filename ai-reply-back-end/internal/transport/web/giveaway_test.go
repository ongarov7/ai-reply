package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/migrations"
)

func TestGiveawayLandingPage(t *testing.T) {
	db, err := database.Open(database.Options{Path: filepath.Join(t.TempDir(), "giveaway.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := database.Migrate(t.Context(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	var cfg config.Config
	cfg.App.PublicBaseURL = "https://example.test/sandbox"
	cfg.Admin.CookieName = "admin_session"
	s, err := New(Deps{Config: cfg, Marketing: marketing.New(db), Limiter: middleware.NewLimiter(), Log: slog.Default()})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.Register(mux)
	get := func(path, agent string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("User-Agent", agent)
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("GET %s = %d, want %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	get("/giveaway?preview=true", "", http.StatusNotFound)
	get("/admin/marketing/preview", "", http.StatusSeeOther)
	preview := httptest.NewRecorder()
	s.renderGiveaway(preview, httptest.NewRequest("GET", "/admin/marketing/preview", nil), true)
	if preview.Code != http.StatusOK || !strings.Contains(preview.Header().Get("X-Robots-Tag"), "noindex") ||
		!strings.Contains(preview.Header().Get("Cache-Control"), "no-store") ||
		!strings.Contains(preview.Body.String(), "Страница не опубликована") {
		t.Fatal("the editor needs a private preview before publishing")
	}
	page, err := s.marketing.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	page.Published = true
	if err := s.marketing.Save(t.Context(), page); err != nil {
		t.Fatal(err)
	}
	body := get("/giveaway", "Macintosh", http.StatusOK)
	for _, want := range []string{
		`<html lang="ru">`, `href="/sandbox/static/giveaway.css?v=`, `src="/sandbox/static/giveaway.jpg"`,
		`content="https://example.test/sandbox/static/giveaway.jpg"`, `href="/sandbox/account?lang=ru"`,
		`href="#install"`, `href="https://apps.apple.com/`, `href="https://play.google.com/`,
		`href="https://www.instagram.com/reply.ai.kz"`, `href="mailto:Kanat272@mail.ru"`,
		`11.5. <a href="/sandbox/privacy?lang=ru">`, `href="/sandbox/offer?lang=ru"`,
		`<tfoot><tr><th scope="row" colspan="2">Итого</th><td>1 000 000 ₸</td>`, "Дата редакции: 25.12.2026",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(body, `href="/sandbox/privacy?lang=ru"`) != 2 || strings.Contains(body, "[ссылка]") ||
		strings.Contains(body, "<script") || strings.Contains(body, "Предпросмотр") {
		t.Error("invalid privacy links or internal content in public page")
	}
	for i := 1; i <= 14; i++ {
		if !strings.Contains(body, fmt.Sprintf("<h3>%d. ", i)) {
			t.Errorf("missing rules section %d", i)
		}
	}
	if strings.Count(body, "<td>100 000 ₸</td>") != 10 {
		t.Error("expected ten prizes")
	}
	dates := []string{"03.01", "10.01", "17.01", "24.01", "31.01", "07.02", "14.02", "21.02", "28.02", "07.03"}
	for i, date := range dates {
		if !strings.Contains(body, fmt.Sprintf(`<th scope="row">%d</th>`, i+1)) ||
			!strings.Contains(body, ">"+date+".2027</time>") {
			t.Errorf("missing stage %d, %s.2027", i+1, date)
		}
	}
	for _, agent := range []string{"iPhone", "Macintosh Mobile", "Android"} {
		if !strings.Contains(get("/giveaway", agent, http.StatusOK), `class="button" href="https://get.ai-reply.kz/"`) {
			t.Errorf("missing direct installation for %s", agent)
		}
	}
	page.Published = false
	page.Revision++
	if err := s.marketing.Save(t.Context(), page); err != nil {
		t.Fatal(err)
	}
	get("/giveaway", "iPhone", http.StatusNotFound)
}

func TestGiveawayCustomVideoAndUntrustedCopy(t *testing.T) {
	s, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.render(w, "giveaway", "giveaway", giveawayView{
		Page: marketing.Page{Title: "<script>x</script>", Description: "1 < 2", ButtonText: "Скачать",
			ImageURL: "/marketing/media/cover.jpg", VideoURL: "/marketing/media/movie.mp4"},
		BasePath: "/sandbox", EnrollmentOpen: true,
	})
	body := w.Body.String()
	for _, want := range []string{`<video controls playsinline preload="metadata"`, `poster="/sandbox/marketing/media/cover.jpg"`,
		`src="/sandbox/marketing/media/movie.mp4"`, "&lt;script&gt;x&lt;/script&gt;", "1 &lt; 2", "Войти и принять условия"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "autoplay") || strings.Contains(body, "<script>") {
		t.Error("unexpected autoplay or unescaped editor input")
	}
}
