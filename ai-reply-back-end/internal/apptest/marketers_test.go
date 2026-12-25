package apptest

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/repository"
)

const (
	marketerAccounts = "/api/v1/admin/marketers"
	marketerEmail    = "campaigns@aireply.test"
	marketerPassword = "test-marketing-passphrase"
)

func (h *harness) createMarketer(headers map[string]string) string {
	h.t.Helper()
	res := h.do(http.MethodPost, marketerAccounts, map[string]string{
		"name": "Әсем", "email": strings.ToUpper(marketerEmail), "password": marketerPassword,
	}, headers)
	mustStatus(h.t, res, http.StatusCreated, "")
	if res.str("id") == "" {
		h.t.Fatal("missing marketer id")
	}
	return res.str("id")
}

func (h *harness) signInMarketer(password string) map[string]string {
	h.t.Helper()
	res := h.adminLogin("admin", marketerEmail, password)
	want := "/admin/marketing"
	if strings.HasSuffix(strings.TrimRight(h.cfg.App.PublicBaseURL, "/"), "/sandbox") {
		want = "/sandbox" + want
	}
	if res.status != http.StatusSeeOther || res.location != want || res.session == nil {
		h.t.Fatalf("unexpected marketer login: %d %q", res.status, res.location)
	}
	headers := map[string]string{"Cookie": res.session.String()}
	session := h.do(http.MethodGet, "/api/v1/admin/session", nil, headers)
	mustStatus(h.t, session, http.StatusOK, "")
	if session.str("admin", "role") != "marketer" || session.str("csrf") == "" || session.body["payment_mode"] != nil {
		h.t.Fatal("incorrect marketer session metadata")
	}
	headers["X-CSRF-Token"] = session.str("csrf")
	return headers
}

func TestMarketerAccessBoundaries(t *testing.T) {
	h := newHarness(t, withEnv("SIMULATOR_ENABLED", "true"))
	full := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	id := h.createMarketer(full)
	marketer := h.signInMarketer(marketerPassword)
	for _, headers := range []map[string]string{full, marketer} {
		res := h.do(http.MethodGet, "/admin/marketing", nil, headers)
		if res.status != http.StatusOK || res.header.Get("Cache-Control") != "no-store" || strings.Contains(string(res.raw), "admin-app.js") {
			t.Fatalf("expected private marketing shell, got %d", res.status)
		}
	}
	if res := h.do(http.MethodGet, "/admin", nil, marketer); res.status != http.StatusSeeOther || res.header.Get("Location") != "/admin/marketing" {
		t.Fatalf("admin landing = %d, %q", res.status, res.header.Get("Location"))
	}
	for _, path := range []string{"/admin/users", "/admin/settings", "/admin/marketing-other", "/simulator", "/simulator/app"} {
		if res := h.do(http.MethodGet, path, nil, marketer); res.status != http.StatusForbidden {
			t.Errorf("marketer GET %s = %d", path, res.status)
		}
	}
	for _, path := range []string{"/api/v1/admin/dashboard", "/api/v1/admin/users", "/api/v1/admin/plans",
		"/api/v1/admin/settings", "/api/v1/admin/audit", "/api/v1/admin/notifications", "/api/v1/admin/notifications/devices",
		"/api/v1/admin/notifications/campaigns", "/api/v1/simulator/bootstrap", "/api/v1/simulator/account", marketerAccounts} {
		mustStatus(t, h.do(http.MethodGet, path, nil, marketer), http.StatusForbidden, "FORBIDDEN")
	}
	for _, path := range []string{"/api/v1/admin/notifications/campaigns", "/api/v1/admin/settings/limits",
		"/api/v1/simulator/account/reset", marketerAccounts, marketerAccounts + "/" + id + "/password", marketerAccounts + "/" + id + "/status"} {
		mustStatus(t, h.do(http.MethodPost, path, map[string]any{}, marketer), http.StatusForbidden, "FORBIDDEN")
	}
	mustStatus(t, h.do(http.MethodGet, "/api/v1/me", nil, marketer), http.StatusUnauthorized, "UNAUTHORIZED")
	mustStatus(t, h.do(http.MethodPost, "/api/v1/admin/locale", map[string]string{"locale": "kk"}, marketer), http.StatusOK, "")
	delete(marketer, "X-CSRF-Token")
	mustStatus(t, h.do(http.MethodPost, "/api/v1/admin/locale", map[string]string{"locale": "ru"}, marketer), http.StatusForbidden, "CSRF_MISMATCH")
	if h.adminLogin("simulator", marketerEmail, marketerPassword).session != nil {
		t.Fatal("simulator accepted restricted credentials")
	}
	h.exec(`UPDATE admin_users SET role='unrecognized' WHERE id=?`, id)
	mustStatus(t, h.do(http.MethodGet, "/api/v1/admin/session", nil, marketer), http.StatusForbidden, "FORBIDDEN")
}

func TestMarketerCredentialsAndSessionRevocation(t *testing.T) {
	h := newHarness(t)
	full := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	actorID := h.do(http.MethodGet, "/api/v1/admin/session", nil, full).str("admin", "id")
	mustStatus(t, h.do(http.MethodGet, marketerAccounts, nil, nil), http.StatusUnauthorized, "UNAUTHORIZED")
	noCSRF := map[string]string{"Cookie": full["Cookie"]}
	mustStatus(t, h.do(http.MethodPost, marketerAccounts, map[string]string{}, noCSRF), http.StatusForbidden, "CSRF_MISMATCH")
	for _, invalid := range []map[string]string{
		{"email": marketerEmail, "password": "short"},
		{"email": marketerEmail, "password": marketerPassword, "role": "admin"},
		{"email": marketerEmail, "password": marketerPassword, "name": strings.Repeat("a", 81)},
	} {
		mustStatus(t, h.do(http.MethodPost, marketerAccounts, invalid, full), http.StatusBadRequest, "INVALID_REQUEST")
	}
	id := h.createMarketer(full)
	mustStatus(t, h.do(http.MethodPost, marketerAccounts, map[string]string{"email": marketerEmail, "password": marketerPassword}, full), http.StatusConflict, "CONFLICT")
	list := h.do(http.MethodGet, marketerAccounts, nil, full)
	mustStatus(t, list, http.StatusOK, "")
	if len(list.body["marketers"].([]any)) != 1 || !strings.Contains(string(list.raw), marketerEmail) ||
		strings.Contains(string(list.raw), adminEmail) || strings.Contains(string(list.raw), "password") || strings.Contains(string(list.raw), "pbkdf2") {
		t.Fatalf("unexpected list: %s", list.raw)
	}
	status := func(target string, active bool) response {
		return h.do(http.MethodPost, marketerAccounts+"/"+target+"/status", map[string]bool{"is_active": active}, full)
	}
	mustStatus(t, status(actorID, false), http.StatusNotFound, "NOT_FOUND")
	mustStatus(t, h.do(http.MethodPost, marketerAccounts+"/"+id+"/status", map[string]bool{}, full), http.StatusBadRequest, "INVALID_REQUEST")
	current := h.signInMarketer(marketerPassword)
	verified, err := h.store.AdminByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	const replacement = "different-test-passphrase"
	mustStatus(t, h.do(http.MethodPost, marketerAccounts+"/"+id+"/password", map[string]string{"password": replacement}, full), http.StatusOK, "")
	mustStatus(t, h.do(http.MethodGet, "/api/v1/admin/session", nil, current), http.StatusUnauthorized, "UNAUTHORIZED")
	if _, err := h.store.CreateAdminSession(t.Context(), verified, repository.AdminSession{}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal("stale credentials could create a new session after a reset")
	}
	if h.adminLogin("admin", marketerEmail, marketerPassword).session != nil {
		t.Fatal("old password still accepted")
	}
	current = h.signInMarketer(replacement)
	mustStatus(t, status(id, false), http.StatusOK, "")
	if h.adminLogin("admin", marketerEmail, replacement).session != nil {
		t.Fatal("disabled marketer signed in")
	}
	mustStatus(t, status(id, true), http.StatusOK, "")
	mustStatus(t, h.do(http.MethodGet, "/api/v1/admin/session", nil, current), http.StatusUnauthorized, "UNAUTHORIZED")
	h.signInMarketer(replacement)
	if h.scalar(`SELECT COUNT(*) FROM admin_audit_logs WHERE action LIKE 'marketer.%' AND admin_id=? AND entity_id=?`, actorID, id) != 4 {
		t.Fatal("missing marketer access audit events")
	}
	if h.dbContains(marketerPassword) || h.dbContains(replacement) {
		t.Fatal("password stored as plaintext")
	}
}

func TestMarketerAuditFailureRollsBack(t *testing.T) {
	h := newHarness(t)
	full := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	id := h.createMarketer(full)
	active := h.signInMarketer(marketerPassword)
	h.exec(`CREATE TRIGGER fail_marketer_audit BEFORE INSERT ON admin_audit_logs
		WHEN NEW.action LIKE 'marketer.%' BEGIN SELECT RAISE(ABORT, 'test audit unavailable'); END`)
	mustStatus(t, h.do(http.MethodPost, marketerAccounts+"/"+id+"/status", map[string]bool{"is_active": false}, full), http.StatusInternalServerError, "INTERNAL_ERROR")
	mustStatus(t, h.do(http.MethodGet, "/api/v1/admin/session", nil, active), http.StatusOK, "")
}
