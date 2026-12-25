package notifications

import (
	"context"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/repository"
)

// ScheduleCampaign reserves an existing marketing draft. Repeating the
// command with the same parameters is safe, even after the worker ran.
// A daily schedule has an inclusive end date in Kazakhstan local time.
func (s *Service) ScheduleCampaign(ctx context.Context, id string, at time.Time, dailyUntil, actorID string) (domain.CampaignSchedule, bool, error) {
	c, err := s.repo.Campaign(ctx, id)
	if err != nil {
		return domain.CampaignSchedule{}, false, err
	}
	if c.Category != domain.CategoryMarketing || c.NotificationType != domain.TypeCampaign {
		return domain.CampaignSchedule{}, false, domain.InvalidField("category", "only marketing campaigns can be scheduled")
	}
	if err := s.checkStoredCampaign(c); err != nil {
		return domain.CampaignSchedule{}, false, err
	}
	at = at.In(domain.MarketingLocation).Truncate(time.Millisecond)
	if c.Status != domain.CampaignDraft {
		return existingSchedule(c, at, dailyUntil)
	}
	now := s.clock.Now()
	if !at.After(now) || at.Year() > 9999 {
		return domain.CampaignSchedule{}, false, domain.InvalidField("scheduled_at", "a future date and time is required")
	}
	if dailyUntil != "" {
		end, err := time.ParseInLocation(time.DateOnly, dailyUntil, domain.MarketingLocation)
		if err != nil || !at.Before(end.AddDate(0, 0, 1)) {
			return domain.CampaignSchedule{}, false, domain.InvalidField("daily_until", "use YYYY-MM-DD on or after the first send")
		}
	}
	if !s.Ready() {
		return domain.CampaignSchedule{}, false, domain.ErrPushDisabled
	}
	scheduled, err := s.repo.ScheduleCampaign(ctx, id, actorID, at, dailyUntil, now)
	if err != nil {
		return domain.CampaignSchedule{}, false, err
	}
	if !scheduled {
		current, err := s.repo.Campaign(ctx, id)
		if err != nil {
			return domain.CampaignSchedule{}, false, err
		}
		return existingSchedule(current, at, dailyUntil)
	}
	s.log.Info("campaign scheduled", "campaign_id", id, "first_at", at, "daily_until", dailyUntil)
	return domain.CampaignSchedule{FirstAt: at, NextAt: &at, DailyUntil: dailyUntil}, true, nil
}

func existingSchedule(c domain.Campaign, at time.Time, until string) (domain.CampaignSchedule, bool, error) {
	if c.Status != domain.CampaignCancelled && c.Schedule != nil && c.Schedule.FirstAt.Equal(at) && c.Schedule.DailyUntil == until {
		return *c.Schedule, false, nil
	}
	return domain.CampaignSchedule{}, false, domain.ErrConflict
}

// Only today's daily occurrence is eligible after a restart. Never replay
// several days of advertising in a burst, or send beyond the end date.
func dueScheduleStep(schedule domain.CampaignSchedule, now time.Time) repository.ScheduleStep {
	if schedule.DailyUntil == "" {
		deadline := schedule.FirstAt.Add(DefaultTTL)
		return repository.ScheduleStep{Send: now.Before(deadline), Deadline: deadline}
	}
	local := now.In(domain.MarketingLocation)
	day := local.Format(time.DateOnly)
	if day > schedule.DailyUntil {
		return repository.ScheduleStep{}
	}
	first := schedule.FirstAt.In(domain.MarketingLocation)
	today := time.Date(local.Year(), local.Month(), local.Day(), first.Hour(), first.Minute(), first.Second(),
		first.Nanosecond(), domain.MarketingLocation)
	if local.Before(today) {
		return repository.ScheduleStep{NextAt: &today}
	}
	step := repository.ScheduleStep{Send: true, Deadline: time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, domain.MarketingLocation)}
	if day != schedule.DailyUntil {
		next := today.AddDate(0, 0, 1)
		step.NextAt = &next
	}
	return step
}

// dispatchSchedules runs in the existing push worker before ordinary fan-out.
// No provider is called until a persisted snapshot reaches the delivery queue.
func (s *Service) dispatchSchedules(ctx context.Context) {
	due, err := s.repo.DueCampaigns(ctx, s.clock.Now(), 20)
	if err != nil {
		s.log.Error("scheduled campaigns lookup failed", "error", err.Error())
		return
	}
	for _, c := range due {
		if ctx.Err() != nil {
			return
		}
		if c.Schedule == nil || c.Schedule.NextAt == nil || c.Category != domain.CategoryMarketing || c.NotificationType != domain.TypeCampaign {
			s.log.Error("invalid scheduled marketing campaign", "campaign_id", c.ID)
			continue
		}
		q, _, err := s.audienceQuery(ctx, c.Audience, domain.CategoryMarketing)
		if err != nil {
			s.log.Error("scheduled audience lookup failed", "campaign_id", c.ID, "error", err.Error())
			continue
		}
		step := dueScheduleStep(*c.Schedule, q.Now)
		if s.checkStoredCampaign(c) != nil {
			// An old unsafe schedule must stop, including its future repeats.
			step = repository.ScheduleStep{}
		}
		id, err := s.repo.AdvanceCampaign(ctx, c, step, q, campaignTexts(c))
		if err != nil {
			s.log.Error("scheduled campaign dispatch failed", "campaign_id", c.ID, "error", err.Error())
		} else if id != "" {
			s.log.Info("campaign queued", "event", "push_campaign_queued", "campaign_id", id, "schedule_id", c.ID)
		}
	}
}
