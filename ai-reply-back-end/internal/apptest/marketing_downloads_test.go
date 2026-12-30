package apptest

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

const marketingDownloads = marketingAPI + "/downloads"

func (h *harness) checkDownloadsBoot(headers map[string]string, want bool) {
	h.t.Helper()
	page := h.do(http.MethodGet, "/admin/marketing", nil, headers)
	mustStatus(h.t, page, http.StatusOK, "")
	_, after, found := strings.Cut(string(page.raw), `<script id="marketing-data" type="application/json">`)
	data, _, closed := strings.Cut(after, "</script>")
	var boot map[string]any
	if !found || !closed || json.Unmarshal([]byte(data), &boot) != nil || boot["downloads"] != want {
		h.t.Fatalf("marketing boot downloads = %v, want %v", boot["downloads"], want)
	}
}

func TestMarketingDownloadsAccess(t *testing.T) {
	h := newHarness(t)
	admin := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	h.createMarketer(admin)
	other := h.signInMarketer(marketerPassword)
	h.checkDownloadsBoot(admin, true)
	h.checkDownloadsBoot(other, false)
	mustStatus(t, h.do(http.MethodGet, marketingDownloads, nil, nil), http.StatusUnauthorized, "UNAUTHORIZED")
	mustStatus(t, h.do(http.MethodGet, marketingDownloads, nil, other), http.StatusForbidden, "FORBIDDEN")
	mustStatus(t, h.do(http.MethodGet, marketingDownloads, nil, admin), http.StatusOK, "")
	// A marketer without downloads still has access to existing campaign tools.
	mustStatus(t, h.do(http.MethodGet, marketingCampaigns, nil, other), http.StatusOK, "")
}

func TestMarketingDownloadsFirstRegistrations(t *testing.T) {
	// The marketing calendar stays on Almaty time even if quota days use UTC.
	h := newHarness(t, withEnv("MARKETING_DOWNLOADS_EMAIL", marketerEmail), withEnv("DEFAULT_TIMEZONE", "UTC"))
	now := time.Date(2026, 12, 28, 21, 37, 12, 123_000_000, time.UTC)
	h.clock.T, h.pushClock.T = now, now
	admin := h.signInAdmin().headers(h.cfg.Admin.CookieName)
	id := h.createMarketer(admin)
	operator := h.signInMarketer(marketerPassword)
	h.checkDownloadsBoot(operator, true)
	mustStatus(t, h.do(http.MethodGet, "/api/v1/admin/dashboard", nil, operator), http.StatusForbidden, "FORBIDDEN")
	const email = "private-user@example.com"
	user := h.signIn(email)

	midnight := time.Date(2026, 12, 28, 19, 0, 0, 0, time.UTC)
	register := func(at time.Time, seed int, platform string) {
		t.Helper()
		h.pushClock.T = at
		body := installation(installID(seed), platform, "")
		body["notification_permission"], body["notifications_enabled"] = "denied", false
		h.mustRegister(body, "")
	}
	register(midnight.AddDate(0, 0, -29).Add(-time.Millisecond), 801, "ios")
	register(midnight.AddDate(0, 0, -29), 802, "android")
	register(now.Add(-24*time.Hour), 803, "ios")
	register(now.Add(-24*time.Hour+time.Millisecond), 804, "android")
	register(midnight.Add(-time.Millisecond), 805, "ios")
	register(midnight, 806, "android")
	register(now, 807, "ios")
	// Sign-in and enabling push update an existing installation, even across days.
	h.mustRegister(installation(installID(805), "ios", fcmToken(805)), user.access)
	register(now.Add(time.Millisecond), 808, "android")
	h.pushClock.T = now
	h.exec(`INSERT INTO app_installations (id, installation_id, platform, first_seen_at, last_seen_at, created_at, updated_at)
		VALUES ('desktop', 'desktop-installation', 'windows', ?, ?, ?, ?)`, now.UnixMilli(), now.UnixMilli(), now.UnixMilli(), now.UnixMilli())

	res := h.do(http.MethodGet, marketingDownloads, nil, operator)
	mustStatus(t, res, http.StatusOK, "")
	if res.header.Get("Cache-Control") != "no-store" {
		t.Fatal("downloads must not be cached")
	}
	for _, private := range []string{email, user.userID, installID(805), installID(806), fcmToken(805), "installation_id", "device_model", "push_token", "user_id"} {
		if strings.Contains(string(res.raw), private) {
			t.Fatal("downloads exposed a private field or identifier")
		}
	}
	at, err := time.Parse(time.RFC3339, res.str("updated_at"))
	if err != nil || at.Format(time.RFC3339) != "2026-12-29T02:37:12+05:00" {
		t.Fatalf("unexpected update time %q", res.str("updated_at"))
	}
	if got := res.str("last_report_day"); got != "2026-12-27" {
		t.Fatalf("last completed Pacific day when stores are off: %q", got)
	}
	for _, platform := range []string{"ios", "android"} {
		if res.str("stores", platform, "state") != "off" {
			t.Fatalf("unconfigured store %s: %v", platform, res.body["stores"])
		}
	}
	if reports, ok := res.body["reports"].([]any); !ok || len(reports) != 0 {
		t.Fatalf("expected no store reports, got %v", res.body["reports"])
	}
	days, _ := res.body["days"].([]any)
	hours, _ := res.body["hours"].([]any)
	if len(days) != 30 || len(hours) != 3 {
		t.Fatalf("got %d days and %d hours, want 30 and 3", len(days), len(hours))
	}
	check := func(value any, date string, ios, android float64) {
		t.Helper()
		row, ok := value.(map[string]any)
		if !ok || (date != "" && row["date"] != date) || row["ios"] != ios || row["android"] != android {
			t.Errorf("got %v, want %q ios=%v android=%v", value, date, ios, android)
		}
	}
	check(days[0], "2026-11-30", 0, 1)
	check(days[1], "2026-12-01", 0, 0)
	check(days[28], "2026-12-28", 2, 1)
	check(days[29], "2026-12-29", 1, 1)
	check(hours[0], "00:00", 0, 1)
	check(hours[1], "01:00", 0, 0)
	check(hours[2], "02:00", 1, 0)
	check(res.body["yesterday"], "", 1, 0)

	mustStatus(t, h.do(http.MethodPost, marketerAccounts+"/"+id+"/status", map[string]bool{"is_active": false}, admin), http.StatusOK, "")
	mustStatus(t, h.do(http.MethodGet, marketingDownloads, nil, operator), http.StatusUnauthorized, "UNAUTHORIZED")
}

func TestMarketingDownloadsTestActivity(t *testing.T) {
	h := newHarness(t, withReviewLogin(withEnv("MARKETING_DOWNLOADS_EMAIL", marketerEmail))...)
	now := time.Date(2026, 12, 30, 10, 30, 0, 0, time.UTC) // 15:30 Almaty
	h.clock.T, h.pushClock.T = now, now
	h.createMarketer(h.signInAdmin().headers(h.cfg.Admin.CookieName))
	operator := h.signInMarketer(marketerPassword)
	mustStatus(t, h.requestEmailCode(reviewAddress), http.StatusOK, "")
	account := h.verifyEmailCode(reviewAddress, reviewCode)
	mustStatus(t, account, http.StatusOK, "")
	reviewer := account.str("user", "id")
	yesterday := now.AddDate(0, 0, -1)
	for i, row := range []struct {
		platform, model, user string
		at                    time.Time
	}{
		{"ios", "iPad", reviewer, now.AddDate(0, 0, -31)},
		{"android", "OnePlus8Pro", reviewer, yesterday},
		{"android", "sdk_gphone64_arm64", "", yesterday.Add(time.Millisecond)},
		{"android", "sdk_gphone64_arm64", reviewer, now}, // overlap counts once
		{"android", "SDK_GPHONE64_x86_64", "", now},
		{"android", "OnePlus8Pro", "", now},
		{"android", "sdkXgphone", "", now},
		{"ios", "sdk_gphone", "", now},
		{"ios", "iPhone", reviewer, now},
		{"android", "sdk_gphone", "", now.Add(time.Millisecond)},
	} {
		h.exec(`INSERT INTO app_installations
			(id,installation_id,platform,device_model,user_id,first_seen_at,last_seen_at,created_at,updated_at)
			VALUES (?1,?1,?2,?3,NULLIF(?4,''),?5,?5,?5,?5)`, installID(i+800), row.platform, row.model, row.user, row.at.UnixMilli())
	}
	res := h.do(http.MethodGet, marketingDownloads, nil, operator)
	mustStatus(t, res, http.StatusOK, "")
	for _, private := range []string{reviewAddress, reviewer, "OnePlus8Pro", "sdk_gphone", installID(800)} {
		if strings.Contains(string(res.raw), private) {
			t.Fatal("test classification disclosed an identifier")
		}
	}
	if res.num("total", "ios") != 3 || res.num("total", "android") != 6 ||
		res.num("tests", "total", "ios") != 2 || res.num("tests", "total", "android") != 4 ||
		res.num("tests", "yesterday", "android") != 1 {
		t.Fatalf("wrong test subset: %s", res.raw)
	}
	tests := res.body["tests"].(map[string]any)
	for _, key := range []string{"days", "hours"} {
		all, subset := res.body[key].([]any), tests[key].([]any)
		if len(all) != len(subset) {
			t.Fatalf("unaligned %s", key)
		}
		for i, v := range subset {
			row := v.(map[string]any)
			var ios, android float64
			if i == len(subset)-1 {
				ios, android = 1, 2
			} else if key == "days" && i == len(subset)-2 {
				android = 2
			}
			if row["date"] != all[i].(map[string]any)["date"] || row["ios"] != ios || row["android"] != android {
				t.Errorf("unexpected %s[%d]: %+v", key, i, row)
			}
		}
	}
}
