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

type Activity struct {
	Total     Counts  `json:"total"`
	Yesterday Counts  `json:"yesterday"`
	Days      []Point `json:"days"`
	Hours     []Point `json:"hours"`
}

type Dashboard struct {
	Activity                        // All retained iOS and Android installations, including Tests.
	Tests         Activity          `json:"tests"`
	UpdatedAt     time.Time         `json:"updated_at"`
	FirstDay      string            `json:"first_day,omitempty"`
	LastReportDay string            `json:"last_report_day"` // Last complete PT day, even if unpublished.
	Reports       []Report          `json:"reports"`
	Stores        map[string]Status `json:"stores"`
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
	d.LastReportDay = end.Format(time.DateOnly)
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

const activityDays = 30

func newActivity(begin, now time.Time) Activity {
	a := Activity{Days: make([]Point, activityDays), Hours: make([]Point, now.Hour()+1)}
	for i := range a.Days {
		a.Days[i].Date = begin.AddDate(0, 0, i).Format(time.DateOnly)
	}
	for i := range a.Hours {
		a.Hours[i].Date = fmt.Sprintf("%02d:00", i)
	}
	return a
}

func (a *Activity) add(bucket int, platform string, count, previous int64) {
	add := func(c *Counts, n int64) {
		if platform == domain.PlatformIOS {
			c.IOS += n
		} else {
			c.Android += n
		}
	}
	add(&a.Total, count)
	add(&a.Yesterday, previous)
	if bucket >= 0 {
		add(&a.Days[min(bucket, activityDays-1)].Counts, count)
	}
	if bucket >= activityDays-1 {
		add(&a.Hours[bucket-(activityDays-1)].Counts, count)
	}
}

func (s *Service) installations(ctx context.Context, d *Dashboard, now time.Time) error {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	begin := today.AddDate(0, 0, 1-activityDays)
	d.Activity = newActivity(begin, now)
	d.Tests = newActivity(begin, now)

	// Classify in the same scan as the raw counts. The uncorrelated query
	// resolves the configured account once. An installation can match both
	// signals, and its current association can change after sign-in or logout.
	rows, err := s.db.Reader().QueryContext(ctx, `
		SELECT CASE WHEN first_seen_at < ?1 THEN -1
		            WHEN first_seen_at < ?2 THEN (first_seen_at-?1)/86400000
		            ELSE ?6+(first_seen_at-?2)/3600000 END AS bucket,
		       platform,
		       CASE WHEN (platform='android' AND lower(device_model) GLOB 'sdk_gphone*')
		               OR user_id = (SELECT id FROM users WHERE email = NULLIF(?7,'') AND deleted_at IS NULL)
		            THEN 1 ELSE 0 END AS is_test,
		       count(*), min(first_seen_at),
		       sum(first_seen_at BETWEEN ?3 AND ?4)
		FROM app_installations
		WHERE platform IN ('ios','android') AND first_seen_at <= ?5
		GROUP BY bucket, platform, is_test`,
		begin.UnixMilli(), today.UnixMilli(), today.AddDate(0, 0, -1).UnixMilli(),
		now.AddDate(0, 0, -1).UnixMilli(), now.UnixMilli(), activityDays-1, s.reviewEmail)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var bucket int
		var platform string
		var isTest bool
		var count, first, previous int64
		if err := rows.Scan(&bucket, &platform, &isTest, &count, &first, &previous); err != nil {
			return err
		}
		date := time.UnixMilli(first).In(now.Location()).Format(time.DateOnly)
		if d.FirstDay == "" || date < d.FirstDay {
			d.FirstDay = date
		}
		d.Activity.add(bucket, platform, count, previous)
		if isTest {
			d.Tests.add(bucket, platform, count, previous)
		}
	}
	return rows.Err()
}
