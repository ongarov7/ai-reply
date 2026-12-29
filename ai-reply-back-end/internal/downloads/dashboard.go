package downloads

import (
	"context"
	"fmt"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

type Counts struct {
	IOS     int64 `json:"ios"`
	Android int64 `json:"android"`
}

type Point struct {
	Date string `json:"date"`
	Counts
}

// A missing store report is always null, including the unpublished tail.
type Report struct {
	Date    string `json:"date"`
	IOS     *int64 `json:"ios"`
	Android *int64 `json:"android"`
}

type Status struct {
	State  string `json:"state"`
	Latest string `json:"latest,omitempty"`
}

type Dashboard struct {
	UpdatedAt time.Time         `json:"updated_at"`
	Total     Counts            `json:"total"`
	FirstDay  string            `json:"first_day,omitempty"`
	Yesterday Counts            `json:"yesterday"`
	Days      []Point           `json:"days"`
	Hours     []Point           `json:"hours"`
	Reports   []Report          `json:"reports"`
	Stores    map[string]Status `json:"stores"`
}

func (s *Service) Dashboard(ctx context.Context, at time.Time) (Dashboard, error) {
	now := at.In(domain.MarketingLocation)
	d := Dashboard{UpdatedAt: now, Reports: []Report{}, Stores: map[string]Status{
		domain.PlatformIOS: {State: "off"}, domain.PlatformAndroid: {State: "off"},
	}}
	if err := s.installations(ctx, &d, now); err != nil {
		return Dashboard{}, err
	}
	end := lastReportDay(now)
	begin := end.AddDate(0, 0, 1-reportDays)
	for _, src := range s.sources {
		daily, err := s.cached(ctx, src, begin, end)
		status := Status{State: "waiting"}
		if len(daily) > 0 {
			status.State = "ok"
			if len(d.Reports) == 0 {
				d.Reports = make([]Report, reportDays)
				for i := range d.Reports {
					d.Reports[i].Date = begin.AddDate(0, 0, i).Format(time.DateOnly)
				}
			}
			for i := range d.Reports {
				p := &d.Reports[i]
				if n, ok := daily[p.Date]; ok {
					status.Latest = p.Date
					if src.platform == domain.PlatformIOS {
						p.IOS = &n
					} else {
						p.Android = &n
					}
				}
			}
		}
		if err != nil || src.failed.Load() {
			status.State = "error"
		}
		d.Stores[src.platform] = status
	}
	return d, nil
}

func (s *Service) installations(ctx context.Context, d *Dashboard, now time.Time) error {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	begin := today.AddDate(0, 0, -29)
	d.Days = make([]Point, 30)
	d.Hours = make([]Point, now.Hour()+1)
	for i := range d.Days {
		d.Days[i].Date = begin.AddDate(0, 0, i).Format(time.DateOnly)
	}
	for i := range d.Hours {
		d.Hours[i].Date = fmt.Sprintf("%02d:00", i)
	}

	// A single covering-index scan yields retained totals, the last 30 days,
	// today's hours and a like-for-like comparison with yesterday. An ID that
	// re-syncs on sign-in or token rotation keeps its original first_seen_at.
	rows, err := s.db.Reader().QueryContext(ctx, `
		SELECT CASE WHEN first_seen_at < ?1 THEN -1
		            WHEN first_seen_at < ?2 THEN (first_seen_at-?1)/86400000
		            ELSE 29+(first_seen_at-?2)/3600000 END AS bucket,
		       platform, count(*), min(first_seen_at),
		       sum(first_seen_at BETWEEN ?3 AND ?4)
		FROM app_installations
		WHERE platform IN ('ios','android') AND first_seen_at <= ?5
		GROUP BY bucket, platform`,
		begin.UnixMilli(), today.UnixMilli(), today.AddDate(0, 0, -1).UnixMilli(), now.AddDate(0, 0, -1).UnixMilli(), now.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var bucket int
		var platform string
		var count, first, previous int64
		if err := rows.Scan(&bucket, &platform, &count, &first, &previous); err != nil {
			return err
		}
		date := time.UnixMilli(first).In(now.Location()).Format(time.DateOnly)
		if d.FirstDay == "" || date < d.FirstDay {
			d.FirstDay = date
		}
		add := func(c *Counts, n int64) {
			if platform == domain.PlatformIOS {
				c.IOS += n
			} else {
				c.Android += n
			}
		}
		add(&d.Total, count)
		add(&d.Yesterday, previous)
		if bucket >= 0 {
			add(&d.Days[min(bucket, 29)].Counts, count)
		}
		if bucket >= 29 {
			add(&d.Hours[bucket-29].Counts, count)
		}
	}
	return rows.Err()
}
