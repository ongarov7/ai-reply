package apptest

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/internal/transport/api"
)

func TestMarketingPageAndMediaAccess(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	m := marketing.New(h.db)
	p, err := m.Page(ctx)
	if err != nil || p.Published || p.Revision != 0 {
		t.Fatal(p, err)
	}
	full := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	actor := h.createMarketer(full)
	editor := h.signInMarketer(marketerPassword)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	path, err := m.Upload(ctx, actor, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, headers map[string]string, want int) {
		t.Helper()
		if r := h.do("GET", path, nil, headers); r.status != want {
			t.Fatalf("%s: %d want %d", path, r.status, want)
		}
	}
	get("/giveaway", nil, 404)
	get(path, nil, 404)
	get(path, editor, 200)
	get("/admin/marketing/preview", editor, 200)
	p.ImageURL = "https://example.com/tracker"
	if err := m.Save(ctx, p); !errors.Is(err, domain.ErrInvalidRequest) {
		t.Fatal(err)
	}
	p.ImageURL = path
	p.Published = true
	if err := m.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(ctx, p); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale edit accepted", err)
	}
	get("/giveaway", nil, 200)
	get(path, nil, 200)
	p.Revision++
	p.Published = false
	if err := m.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	get(path, nil, 404)
	h.exec("UPDATE admin_users SET role='viewer' WHERE id=?", actor)
	get(path, editor, 404)
	get("/api/v1/admin/marketing/page", editor, 403)
	get(path, full, 200)
}

func TestMarketingEnrollmentBoundsAndCandidates(t *testing.T) {
	h := newHarness(t, approvedEntitlements())
	ctx := t.Context()
	m := marketing.New(h.db)
	u := h.signIn("participant@example.com")
	first := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
	cutoff := time.Date(2027, 1, 2, 19, 0, 0, 0, time.UTC)
	end := time.Date(2027, 3, 6, 19, 0, 0, 0, time.UTC)
	if !marketing.Draw(1).Equal(cutoff) || !marketing.Draw(10).Equal(end) {
		t.Fatal("wrong draw dates")
	}
	if _, err := m.Consent(ctx, u.userID, true, first); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("unpublished acceptance", err)
	}
	p, _ := m.Page(ctx)
	p.Published = true
	if err := m.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{first.Add(-time.Millisecond), end} {
		if _, err := m.Consent(ctx, u.userID, true, at); !errors.Is(err, domain.ErrConflict) {
			t.Fatal("outside window", err)
		}
	}
	for _, at := range []time.Time{first, end.Add(-time.Millisecond)} {
		if c, err := m.Consent(ctx, u.userID, true, at); err != nil || !c.Accepted || !c.Active {
			t.Fatal(c, err)
		}
	}
	num := int64(h.scalar("SELECT number FROM giveaway_consents WHERE user_id=? AND accepted_at=?", u.userID, first.UnixMilli()))
	expect := func(stage int, want ...int64) {
		t.Helper()
		got, err := m.Candidates(ctx, stage, cutoff.Add(time.Hour))
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("stage %d: got %v want %v (%v)", stage, got, want, err)
		}
	}
	expect(1)
	h.bankPro("bank", u.userID, first, end)
	expect(1, num)
	h.exec("UPDATE bcc_subscription_periods SET revoked_at=1")
	expect(1)
	h.exec(`INSERT INTO apple_subscriptions(original_transaction_id,user_id,transaction_id,product_id,plan_id,environment,purchased_at,expires_at,signed_at,updated_at)
 VALUES('chain',?,'tx','pro',?,'Production',?,?,0,0)`, u.userID, h.planID("pro_yearly"), first.UnixMilli(), end.UnixMilli())
	h.exec(`INSERT INTO iap_purchases(id,user_id,provider,environment,product_code,transaction_id,original_transaction_id,status,purchased_at,created_at,updated_at)
 VALUES('order1',?,'app_store','Production','pro_yearly','tx','chain','granted',?,0,0)`, u.userID, first.UnixMilli())
	expect(1)
	h.exec("UPDATE iap_purchases SET price_milliunits=1")
	expect(1, num)
	h.exec(`INSERT INTO iap_purchases(id,user_id,provider,environment,product_code,transaction_id,original_transaction_id,status,purchased_at,created_at,updated_at,price_milliunits)
 VALUES('renewal',?,'app_store','Production','pro_yearly','renewed','chain','granted',?,0,0,1)`, u.userID, cutoff.UnixMilli())
	h.exec("UPDATE apple_subscriptions SET transaction_id='renewed',purchased_at=?", cutoff.UnixMilli())
	expect(1, num)
	h.exec("UPDATE iap_purchases SET purchased_at=? WHERE id='order1'", first.UnixMilli()-1)
	expect(1)
	h.exec("UPDATE iap_purchases SET status='refunded'")
	expect(1)
	h.exec(`INSERT INTO google_subscriptions(token_hash,user_id,product_id,product_code,plan_id,environment,state,order_id,started_at,expires_at,granted_at,read_at,updated_at)
 VALUES('token',?,'pro','pro_monthly',?,'Production',?,'GPA.1',?,?,0,0,0)`, u.userID, h.planID("pro_monthly"), domain.GoogleSubActive, first.UnixMilli(), end.UnixMilli())
	h.exec(`INSERT INTO iap_purchases(id,user_id,provider,environment,product_code,transaction_id,original_transaction_id,order_id,status,purchased_at,created_at,updated_at)
 VALUES('order2',?,'google_play','Production','pro_monthly','token','token','GPA.1','granted',?,0,0)`, u.userID, first.UnixMilli())
	expect(1, num)
	h.exec("UPDATE google_subscriptions SET revoked_at=1")
	expect(1)
	h.exec("UPDATE google_subscriptions SET revoked_at=NULL")
	h.exec("UPDATE giveaway_consents SET accepted_at=?", cutoff.UnixMilli())
	expect(1)
	expect(2, num)
	if err := m.SetWinner(ctx, 2, 0, num, marketing.Draw(2)); err != nil {
		t.Fatal(err)
	}
	expect(3)
	if err := m.SetWinner(ctx, 3, 0, num, marketing.Draw(3)); !errors.Is(err, domain.ErrInvalidRequest) {
		t.Fatal("repeat winner", err)
	}
	h.exec("DELETE FROM users WHERE id=?", u.userID)
	if h.scalar("SELECT count(*) FROM giveaway_consents") != 0 {
		t.Fatal("account retained")
	}
}

func TestMarketingWebConsentIdentityAndOrigin(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	m := marketing.New(h.db)
	u := h.signIn("consent@example.com")
	code, err := h.authSvc.CreateWebPaymentHandoff(ctx, u.userID, "ru")
	if err != nil {
		t.Fatal(err)
	}
	web, err := h.authSvc.ConsumeWebPaymentHandoff(ctx, code.Code, auth.DeviceInfo{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	api.New(api.Deps{Config: h.cfg, Marketing: m, Auth: h.authSvc, Limiter: middleware.NewLimiter()}).RegisterWebAccount(mux, nil, nil)
	request := func(origin, id, version, action string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/account/api/giveaway", strings.NewReader(`{"expected_user_id":"`+id+`",`+action+`,"version":"`+version+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Requested-With", "AIReplyAccount")
		r.Header.Set("Origin", origin)
		r.AddCookie(&http.Cookie{Name: "aireply_web_session", Value: web.RefreshToken})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d %s", w.Code, want, w.Body.String())
		}
	}
	post := func(origin, id, version string, want int) {
		request(origin, id, version, `"accepted":true`, want)
	}
	origin := h.cfg.App.PublicBaseURL
	request(origin, u.userID, marketing.Version, `"push":true`, 409)
	post("https://other.invalid", u.userID, marketing.Version, 403)
	post(origin, u.userID, marketing.Version, 409)
	p, _ := m.Page(ctx)
	p.Published = true
	if err := m.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	post(origin, "different", marketing.Version, 409)
	post(origin, u.userID, "obsolete", 409)
	request(origin, u.userID, marketing.Version, `"push":true,"accepted":true`, 409)
	request(origin, "different", marketing.Version, `"push":true`, 409)
	request("https://other.invalid", u.userID, marketing.Version, `"push":true`, 403)
	if h.scalar("SELECT count(*) FROM giveaway_push_consents") != 0 {
		t.Fatal("invalid preference saved")
	}
	request(origin, u.userID, marketing.Version, `"push":true`, 200)
	if c, err := m.Consent(ctx, u.userID, false, time.Now()); err != nil || !c.Push || c.Accepted {
		t.Fatalf("standalone opt-in: %+v, %v", c, err)
	}
	request(origin, u.userID, marketing.Version, `"push":false`, 200)
	if h.scalar("SELECT count(*) FROM giveaway_consents") != 0 {
		t.Fatal("invalid consent saved")
	}
	if marketing.EnrollmentOpen(time.Now()) {
		post(origin, u.userID, marketing.Version, 200)
	}
	if c, err := m.Consent(ctx, u.userID, false, time.Now()); err != nil || c.Push {
		t.Fatalf("opt-out lost: %+v, %v", c, err)
	}
}
