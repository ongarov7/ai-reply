// Package downloads keeps provider reports separate from the first contact of
// an app installation. Neither series contains customer or device identifiers.
package downloads

import (
	"context"
	"database/sql"
	"log/slog"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

const reportDays = 38 // 30 chart days plus publication lag

type reader interface {
	Fetch(ctx context.Context, from, through time.Time) (map[string]int64, error)
}

type source struct {
	platform, appID string
	reader          reader
	failed          atomic.Bool
}

type Service struct {
	db          *database.DB
	log         *slog.Logger
	sources     []*source
	reviewEmail string
}

func New(db *database.DB, cfg config.StoreReports, log *slog.Logger) *Service {
	s := &Service{db: db, log: log}
	add := func(platform, appID string, r reader, err error) {
		src := &source{platform: platform, appID: appID}
		if err != nil {
			src.failed.Store(true)
			log.Warn("invalid store report configuration", "platform", platform)
		} else {
			src.reader = r
		}
		s.sources = append(s.sources, src)
	}
	if cfg.PlayBucket != "" {
		play, err := NewPlay(cfg.PlayBucket, cfg.PlayPackage, cfg.PlayEmail, cfg.PlayKey)
		add(domain.PlatformAndroid, cfg.PlayPackage, play, err)
	}
	if cfg.AppleIssuer != "" || cfg.AppleKeyID != "" || cfg.AppleKey != "" || cfg.AppleVendor != "" {
		apple, err := NewApple(cfg.AppleIssuer, cfg.AppleKeyID, cfg.AppleKey, cfg.AppleVendor, cfg.AppleAppID)
		add(domain.PlatformIOS, cfg.AppleAppID, apple, err)
	}
	return s
}

// WithReviewEmail configures the normalized app-review address before startup.
func (s *Service) WithReviewEmail(email string) *Service {
	s.reviewEmail = email
	return s
}

// Report labels are Pacific dates, represented as UTC midnight for calendar
// arithmetic only. A completed local day in Almaty may still be in progress there.
func lastReportDay(now time.Time) time.Time {
	pt, _ := time.LoadLocation("America/Los_Angeles") // embedded tzdata
	y, m, d := now.In(pt).Date()
	return time.Date(y, m, d-1, 0, 0, 0, 0, time.UTC)
}

// Run is the only place that contacts the stores. No network calls, credentials
// or cache writes are involved in a marketer's refresh.
func (s *Service) Run(ctx context.Context) {
	if len(s.sources) == 0 {
		return
	}
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		for _, src := range s.sources {
			if src.reader == nil {
				continue
			}
			bounded, cancel := context.WithTimeout(ctx, 2*time.Minute)
			err := s.sync(bounded, src, lastReportDay(time.Now()))
			cancel()
			if ctx.Err() != nil {
				return
			}
			src.failed.Store(err != nil)
			if err != nil {
				s.log.Warn("store report sync failed", "platform", src.platform, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) sync(ctx context.Context, src *source, end time.Time) error {
	begin := end.AddDate(0, 0, 1-reportDays)
	// Play supplies whole months. Apple serves individual days, so only
	// recheck recent dates and fill holes, newest first in bounded batches.
	if src.platform == domain.PlatformAndroid {
		return s.fetch(ctx, src, begin, end)
	}
	known, err := s.cached(ctx, src, begin, end)
	if err != nil {
		return err
	}
	needs := func(day time.Time) bool {
		_, ok := known[day.Format(time.DateOnly)]
		return !ok || end.Sub(day) < 3*24*time.Hour
	}
	for last := end; !last.Before(begin); {
		if !needs(last) {
			last = last.AddDate(0, 0, -1)
			continue
		}
		first := last
		for first.After(begin) && last.Sub(first) < 6*24*time.Hour && needs(first.AddDate(0, 0, -1)) {
			first = first.AddDate(0, 0, -1)
		}
		if err := s.fetch(ctx, src, first, last); err != nil {
			return err
		}
		last = first.AddDate(0, 0, -1)
	}
	return nil
}

func (s *Service) fetch(ctx context.Context, src *source, first, last time.Time) error {
	counts, fetchErr := src.reader.Fetch(ctx, first, last)
	if len(counts) == 0 {
		return fetchErr
	}
	// Preserve previous successes on missing days, partial errors and retries.
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		for date, count := range counts {
			if _, err := tx.ExecContext(ctx, `INSERT INTO store_downloads (platform, app_id, report_day, quantity)
				 VALUES (?,?,?,?) ON CONFLICT(platform,app_id,report_day) DO UPDATE SET quantity=excluded.quantity
				 WHERE quantity<>excluded.quantity`, src.platform, src.appID, date, count); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return fetchErr
}

func (s *Service) cached(ctx context.Context, src *source, first, last time.Time) (map[string]int64, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT report_day, quantity FROM store_downloads
		WHERE platform=? AND app_id=? AND report_day BETWEEN ? AND ?`,
		src.platform, src.appID, first.Format(time.DateOnly), last.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]int64)
	for rows.Next() {
		var date string
		var count int64
		if err := rows.Scan(&date, &count); err != nil {
			return nil, err
		}
		result[date] = count
	}
	return result, rows.Err()
}
