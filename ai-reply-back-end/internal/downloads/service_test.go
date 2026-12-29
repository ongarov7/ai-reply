package downloads

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/migrations"
)

type reportReader func(context.Context, time.Time, time.Time) (map[string]int64, error)

func (r reportReader) Fetch(ctx context.Context, first, last time.Time) (map[string]int64, error) {
	return r(ctx, first, last)
}

func reportDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.Open(database.Options{Path: filepath.Join(t.TempDir(), "reports.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(t.Context(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db
}

func readDashboard(t *testing.T, s *Service, at time.Time) Dashboard {
	t.Helper()
	d, err := s.Dashboard(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLastReportDayPacificMidnight(t *testing.T) {
	for _, test := range []struct{ at, want string }{
		{"2026-01-01T12:59:59+05:00", "2025-12-30"},
		{"2026-01-01T13:00:00+05:00", "2025-12-31"},
		{"2026-07-01T11:59:59+05:00", "2026-06-29"},
		{"2026-07-01T12:00:00+05:00", "2026-06-30"},
	} {
		at, err := time.Parse(time.RFC3339, test.at)
		if err != nil {
			t.Fatal(err)
		}
		if got := lastReportDay(at).Format(time.RFC3339); got != test.want+"T00:00:00Z" {
			t.Errorf("at %s last complete PT day = %s, want %s", test.at, got, test.want)
		}
	}
}

func TestDashboardAlmatyDayAndComparableHours(t *testing.T) {
	db := reportDB(t)
	s := New(db, config.StoreReports{}, slog.Default())
	now := time.Date(2026, 1, 2, 20, 30, 0, 0, time.UTC) // Jan 3, 01:30 in Almaty
	midnight := now.Add(-90 * time.Minute)
	yesterday := midnight.AddDate(0, 0, -1)
	for i, row := range []struct {
		platform string
		at       time.Time
	}{
		{"web", midnight.AddDate(0, 0, -100)},
		{"ios", midnight.AddDate(0, 0, -30)},
		{"android", midnight.AddDate(0, 0, -29)},
		{"ios", yesterday},
		{"android", now.AddDate(0, 0, -1)},
		{"android", now.AddDate(0, 0, -1).Add(time.Millisecond)},
		{"ios", midnight.Add(-time.Millisecond)},
		{"ios", midnight},
		{"android", midnight.Add(time.Hour)},
		{"ios", now},
		{"ios", now.Add(time.Millisecond)},
	} {
		// Repeated contact today must not move an older first contact to today.
		_, err := db.Writer().ExecContext(t.Context(), `INSERT INTO app_installations
			(id,installation_id,platform,first_seen_at,last_seen_at,created_at,updated_at)
			VALUES (?1,?1,?2,?3,?4,?3,?4)`, i, row.platform, row.at.UnixMilli(), now.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	d := readDashboard(t, s, now)
	if d.UpdatedAt.Format(time.RFC3339) != "2026-01-03T01:30:00+05:00" || d.FirstDay != "2025-12-04" ||
		d.Total != (Counts{IOS: 5, Android: 4}) || d.Yesterday != (Counts{IOS: 1, Android: 1}) {
		t.Fatalf("unexpected local totals: %+v", d)
	}
	if len(d.Days) != 30 || d.Days[0] != (Point{"2025-12-05", Counts{Android: 1}}) ||
		d.Days[1].Counts != (Counts{}) || d.Days[28].Counts != (Counts{IOS: 2, Android: 2}) ||
		d.Days[29] != (Point{"2026-01-03", Counts{IOS: 2, Android: 1}}) {
		t.Fatalf("wrong calendar buckets: %+v", d.Days)
	}
	if len(d.Hours) != 2 || d.Hours[0] != (Point{"00:00", Counts{IOS: 1}}) ||
		d.Hours[1] != (Point{"01:00", Counts{IOS: 1, Android: 1}}) {
		t.Fatalf("wrong hourly buckets: %+v", d.Hours)
	}
	if len(d.Reports) != 0 || d.Stores["ios"].State != "off" || d.Stores["android"].State != "off" {
		t.Fatalf("local data leaked into store reports: %+v", d.Stores)
	}
}

func TestDashboardIsolatesStoreCacheAndInvalidCredentials(t *testing.T) {
	db := reportDB(t)
	now := time.Date(2026, 1, 2, 20, 30, 0, 0, time.UTC)
	_, err := db.Writer().ExecContext(t.Context(), `INSERT INTO store_downloads(platform,app_id,report_day,quantity) VALUES
		('ios','123','2026-01-01',0), ('android','kz.app','2025-12-30',8),
		('ios','999','2025-12-31',77), ('android','kz.app','2026-01-02',77),
		('android','other','2026-01-01',77), ('android','kz.app','2025-05-15',77)`)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	off := New(db, config.StoreReports{AppleAppID: "123", PlayPackage: "kz.app"}, log)
	if d := readDashboard(t, off, now); len(d.Reports) != 0 || d.Stores["ios"].State != "off" {
		t.Fatal("unconfigured stores must not expose cached reports")
	}
	s := New(db, config.StoreReports{
		AppleIssuer: "iss", AppleKeyID: "key", AppleVendor: "12345", AppleAppID: "123", AppleKey: "secret-key",
		PlayBucket: "pubsite_prod_rev_123", PlayPackage: "kz.app", PlayEmail: "merchant", PlayKey: "secret-key",
	}, log)
	if len(s.sources) != 2 || strings.Contains(logs.String(), "secret-key") {
		t.Fatal("expected safely disabled credentials")
	}
	for _, src := range s.sources {
		if src.reader != nil {
			t.Fatal("invalid credentials must not create a reader")
		}
	}
	d := readDashboard(t, s, now)
	if d.Stores["ios"] != (Status{"error", "2026-01-01"}) || d.Stores["android"] != (Status{"error", "2025-12-30"}) ||
		len(d.Reports) != reportDays || d.Total != (Counts{}) {
		t.Fatalf("invalid credentials should preserve only matching cached counts: %+v", d)
	}
	last := d.Reports[reportDays-1]
	older := d.Reports[reportDays-3]
	if last.Date != "2026-01-01" || last.IOS == nil || *last.IOS != 0 || last.Android != nil ||
		older.Android == nil || *older.Android != 8 || older.IOS != nil ||
		d.Reports[reportDays-2] != (Report{Date: "2025-12-31"}) {
		t.Fatal("store zero, absent days and platform counts were conflated")
	}
	expired := readDashboard(t, s, now.AddDate(0, 0, reportDays+1))
	if len(expired.Reports) != 0 || expired.Stores["android"].Latest != "" || expired.Stores["ios"].Latest != "" {
		t.Fatal("stale reports outside the rolling window leaked into the dashboard")
	}
}

func TestSyncAppleBackfillsGapsAndRevisesRecentDates(t *testing.T) {
	s := New(reportDB(t), config.StoreReports{}, slog.Default())
	now := time.Date(2026, 1, 2, 20, 30, 0, 0, time.UTC)
	end := lastReportDay(now)
	seen := map[string]bool{}
	var round int64 = 1
	src := &source{platform: "ios", appID: "123", reader: reportReader(func(_ context.Context, from, to time.Time) (map[string]int64, error) {
		if from.After(to) || to.Sub(from) >= 7*24*time.Hour {
			t.Fatalf("unbounded batch %v..%v", from, to)
		}
		batch := map[string]int64{}
		for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
			key := day.Format(time.DateOnly)
			if seen[key] {
				t.Fatalf("duplicate request for %s", key)
			}
			seen[key] = true
			if (round == 1 && key == "2025-12-17") || (round == 2 && key == "2026-01-01") {
				continue
			}
			batch[key] = round
		}
		return batch, nil
	})}
	s.sources = []*source{src}
	if d := readDashboard(t, s, now); d.Stores["ios"].State != "waiting" || len(seen) != 0 {
		t.Fatal("dashboard refresh should not fetch reports")
	}
	if err := s.sync(t.Context(), src, end); err != nil || len(seen) != reportDays {
		t.Fatalf("initial sync got %d days: %v", len(seen), err)
	}
	round, seen = 2, map[string]bool{}
	if err := s.sync(t.Context(), src, end.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 || !seen["2025-12-17"] || !seen["2025-12-31"] || !seen["2026-01-01"] || !seen["2026-01-02"] {
		t.Fatalf("second sync should only refresh three recent dates and the gap: %v", seen)
	}
	d := readDashboard(t, s, now.AddDate(0, 0, 1))
	if d.Stores["ios"] != (Status{"ok", "2026-01-02"}) || len(d.Reports) != reportDays {
		t.Fatalf("incorrect sync status: %v", d.Stores)
	}
	for _, p := range d.Reports {
		var want int64 = 1
		if seen[p.Date] && p.Date != "2026-01-01" { // An omitted date must keep the previous value.
			want = 2
		}
		if p.IOS == nil || *p.IOS != want || p.Android != nil {
			t.Fatalf("expected %d iOS units on %s", want, p.Date)
		}
	}
}

func TestRunPersistsPartialResultsAndStopsOnCancellation(t *testing.T) {
	s := New(reportDB(t), config.StoreReports{}, slog.Default())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var end time.Time
	play := &source{platform: "android", appID: "kz.app", reader: reportReader(func(ctx context.Context, first, last time.Time) (map[string]int64, error) {
		if first != last.AddDate(0, 0, 1-reportDays) {
			t.Fatalf("unexpected Play window: %v..%v", first, last)
		}
		end = last
		return map[string]int64{last.Format(time.DateOnly): 5}, errors.New("older month failed")
	})}
	apple := &source{platform: "ios", appID: "123", reader: reportReader(func(ctx context.Context, _, _ time.Time) (map[string]int64, error) {
		cancel()
		return nil, ctx.Err()
	})}
	s.sources = []*source{play, apple}
	s.Run(ctx)
	if !errors.Is(ctx.Err(), context.Canceled) || !play.failed.Load() || apple.failed.Load() {
		t.Fatal("a failed source should not prevent the next fetch or interfere with shutdown")
	}
	cached, err := s.cached(t.Context(), play, end, end)
	if err != nil || cached[end.Format(time.DateOnly)] != 5 {
		t.Fatalf("partial result lost: %v, %v", cached, err)
	}
}
