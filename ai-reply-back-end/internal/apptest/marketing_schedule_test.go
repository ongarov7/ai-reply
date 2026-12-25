package apptest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/push"
	"github.com/aireply/ai-reply-back-end/internal/repository"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

func (h *harness) scheduleDraft(key, category string) domain.Campaign {
	h.t.Helper()
	author := h.text(`SELECT id FROM admin_users WHERE email = ?`, adminEmail)
	result, err := h.notify.CreateCampaign(context.Background(), author, notifications.CampaignInput{
		Category: category, Title: map[string]string{"ru": "Новости"},
		Body: map[string]string{"ru": "Новая функция"}, Link: "aireply://home",
	}, key, false)
	if err != nil {
		h.t.Fatal(err)
	}
	return result.Campaign
}

func (h *harness) scheduledView(id string) notifications.CampaignView {
	h.t.Helper()
	v, err := h.notify.Campaign(context.Background(), id)
	if err != nil || v.Schedule == nil {
		h.t.Fatalf("cannot read schedule %s: %+v %v", id, v, err)
	}
	return v
}

func TestMarketingScheduleOnlyMarketingDraftsAndFutureTimes(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	draft := h.scheduleDraft("mkt:existing-draft", domain.CategoryMarketing)
	system := h.scheduleDraft("mkt:not-marketing", domain.CategoryMarketing)
	// Simulate a legacy draft, no longer writable through the campaign endpoint.
	h.exec("UPDATE notification_campaigns SET category='system' WHERE id=?", system.ID)
	h.scheduleDraft("test:personal-copy", domain.CategoryMarketing)
	h.scheduleDraft("unrelated-campaign", domain.CategoryMarketing)

	at := h.pushClock.Now().Add(time.Minute)
	for _, test := range []struct {
		id    string
		at    time.Time
		until string
	}{
		{system.ID, at, ""}, {draft.ID, h.pushClock.Now(), ""},
		{draft.ID, at, "not-a-date"}, {draft.ID, at, "2026-03-09"},
	} {
		if _, changed, err := h.notify.ScheduleCampaign(ctx, test.id, test.at, test.until, draft.CreatedBy); changed || !errors.Is(err, domain.ErrInvalidRequest) {
			t.Fatalf("accepted invalid schedule %+v: %v", test, err)
		}
	}
	if _, changed, err := h.notify.ScheduleCampaign(ctx, draft.ID, at, "", draft.CreatedBy); !changed || err != nil {
		t.Fatalf("schedule: %v %v", changed, err)
	}
	if _, changed, err := h.notify.ScheduleCampaign(ctx, draft.ID, at, "", draft.CreatedBy); changed || err != nil {
		t.Fatalf("repeated request changed schedule: %v %v", changed, err)
	}
	if _, _, err := h.notify.ScheduleCampaign(ctx, draft.ID, at.Add(time.Minute), "", draft.CreatedBy); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("changed schedule accepted: %v", err)
	}
	if _, err := h.notify.SendCampaign(ctx, draft.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("early send accepted: %v", err)
	}
	list, total, err := h.notify.MarketingCampaigns(ctx, "", traits.NewPage(10, 0))
	if err != nil || total != 1 || len(list) != 1 || list[0].Campaign.ID != draft.ID || list[0].Schedule == nil {
		t.Fatalf("unexpected marketing list %+v %d %v", list, total, err)
	}
	h.pushClock.Advance(time.Minute - time.Millisecond)
	h.tick()
	if h.scheduledView(draft.ID).Campaign.RecipientSnapshotAt != nil {
		t.Fatal("premature snapshot")
	}
	h.pushClock.Advance(time.Millisecond)
	h.tick()
	if v := h.scheduledView(draft.ID); v.Campaign.Status != domain.CampaignCompleted || v.Schedule.QueuedCount != 1 ||
		v.Schedule.NextAt != nil || v.Schedule.LastCampaignID != draft.ID || !v.Campaign.RecipientSnapshotAt.Equal(at) {
		t.Fatalf("one-off not completed with empty audience: %+v", v)
	}
	if _, changed, err := h.notify.ScheduleCampaign(ctx, draft.ID, at, "", draft.CreatedBy); err != nil || changed {
		t.Fatalf("retry after dispatch changed schedule: %v %v", changed, err)
	}
}

func TestMarketingScheduleReplicasAndOptInAtEachSend(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	draft := h.scheduleDraft("mkt:daily-news", domain.CategoryMarketing)
	// First send 00:00 on March 11 in Kazakhstan, still March 10 in UTC.
	at := time.Date(2026, 3, 10, 19, 0, 0, 0, time.UTC)
	if _, _, err := h.notify.ScheduleCampaign(ctx, draft.ID, at, "2026-03-12", draft.CreatedBy); err != nil {
		t.Fatal(err)
	}
	first := h.signIn("first-recipient@example.com")
	second := h.signIn("second-recipient@example.com")
	h.mustRegister(installation(installID(1), "android", fcmToken(1)), first.access)
	h.mustRegister(installation(installID(2), "ios", fcmToken(2)), second.access)
	h.optInMarketing(first.access)

	db, err := database.Open(database.Options{Path: h.dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	other := notifications.New(notifications.Deps{Repo: repository.New(db), Provider: h.push,
		Installations: h.installations, Config: h.cfg.Push, Log: discardLog(), Clock: h.pushClock})
	h.pushClock.T = at
	var wg sync.WaitGroup
	for _, worker := range []*notifications.Service{h.notify, other} {
		wg.Add(1)
		go func() { defer wg.Done(); worker.Tick(ctx) }()
	}
	wg.Wait()
	other.Tick(ctx)
	day1 := h.scheduledView(draft.ID)
	if day1.Campaign.Status != domain.CampaignScheduled || day1.Schedule.QueuedCount != 1 ||
		day1.Schedule.NextAt == nil || day1.Schedule.NextAt.Format(time.RFC3339) != "2026-03-12T00:00:00+05:00" ||
		day1.Schedule.LastCampaignID == draft.ID || day1.Schedule.LastCampaignID == "" {
		t.Fatalf("invalid series state %+v", day1.Schedule)
	}
	if got := sentTokens(h.push); len(got) != 1 || got[fcmToken(1)] != 1 {
		t.Fatalf("day one: %v", got)
	}
	if _, err := h.notify.SetPreferences(ctx, first.userID, map[string]bool{"marketing": false}); err != nil {
		t.Fatal(err)
	}
	h.optInMarketing(second.access)
	h.pushClock.Advance(24 * time.Hour)
	other.Tick(ctx)
	h.pushClock.Advance(24 * time.Hour)
	h.tick()
	if got := sentTokens(h.push); len(got) != 2 || got[fcmToken(1)] != 1 || got[fcmToken(2)] != 1 {
		t.Fatalf("stale audience or duplicate: %v", got)
	}
	final := h.scheduledView(draft.ID)
	if final.Campaign.Status != domain.CampaignCompleted || final.Schedule.QueuedCount != 2 ||
		final.Schedule.NextAt != nil || final.Schedule.LastCampaignID != draft.ID || final.Stats.Accepted != 1 {
		t.Fatalf("invalid final state %+v", final)
	}
	list, total, err := h.notify.MarketingCampaigns(ctx, domain.CampaignCompleted, traits.NewPage(10, 0))
	if err != nil || total != 2 || len(list) != 2 || list[0].Stats.Accepted != 1 || list[1].Stats.Accepted != 1 {
		t.Fatalf("missing daily report: %+v %v", list, err)
	}
}

func TestMarketingScheduleSnapshotRollbackAndCancelRetries(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	draft := h.scheduleDraft("mkt:rollback", domain.CategoryMarketing)
	user := h.signIn("recipient@example.com")
	h.mustRegister(installation(installID(1), "android", fcmToken(1)), user.access)
	h.optInMarketing(user.access)
	at := h.pushClock.Now().Add(time.Minute)
	if _, _, err := h.notify.ScheduleCampaign(ctx, draft.ID, at, "2026-03-15", draft.CreatedBy); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Writer().Exec(`CREATE TRIGGER fail_snapshot BEFORE INSERT ON notification_deliveries
		BEGIN SELECT RAISE(ABORT, 'snapshot interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	h.pushClock.T = at
	h.tick()
	if s := h.scheduledView(draft.ID).Schedule; s.QueuedCount != 0 || !s.NextAt.Equal(at) || h.scalar("SELECT count(*) FROM notification_campaigns") != 1 {
		t.Fatalf("partial write survived: %+v", s)
	}
	if _, err := h.db.Writer().Exec("DROP TRIGGER fail_snapshot"); err != nil {
		t.Fatal(err)
	}
	h.push.respond(push.Result{Outcome: push.Retry, Code: "UNAVAILABLE", StatusCode: 503})
	h.tick()
	s := h.scheduledView(draft.ID).Schedule
	if s.QueuedCount != 1 || len(h.push.messages()) != 1 {
		t.Fatalf("worker did not recover: %+v", s)
	}
	if _, changed, err := h.notify.CancelCampaign(ctx, draft.ID); !changed || err != nil {
		t.Fatalf("can't cancel: %v %v", changed, err)
	}
	h.pushClock.Advance(time.Hour)
	h.tick()
	h.pushClock.Advance(24 * time.Hour)
	h.tick()
	if len(h.push.messages()) != 1 || h.scheduledView(draft.ID).Schedule.NextAt != nil ||
		h.text("SELECT status FROM notification_deliveries WHERE campaign_id = ?", s.LastCampaignID) != domain.DeliveryCancelled {
		t.Fatal("cancelled schedule retried or dispatched again")
	}
}

func TestMarketingScheduleNoBacklogOrDisabledPublisher(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	actor, err := h.store.CreateAdmin(ctx, domain.AdminUser{Email: "publisher@example.com", Role: "marketer"})
	if err != nil {
		t.Fatal(err)
	}
	daily := h.scheduleDraft("mkt:regular", domain.CategoryMarketing)
	stale := h.scheduleDraft("mkt:expired", domain.CategoryMarketing)
	revoked := h.scheduleDraft("mkt:revoked", domain.CategoryMarketing)
	at := h.pushClock.Now().Add(time.Hour)
	if _, _, err := h.notify.ScheduleCampaign(ctx, daily.ID, at, "2026-03-15", daily.CreatedBy); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.notify.ScheduleCampaign(ctx, stale.ID, at, "", stale.CreatedBy); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.notify.ScheduleCampaign(ctx, revoked.ID, at, "2026-03-15", actor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Writer().Exec("UPDATE admin_users SET is_active = 0 WHERE id = ?", actor.ID); err != nil {
		t.Fatal(err)
	}
	h.pushClock.Advance(48 * time.Hour)
	h.tick()
	for _, id := range []string{stale.ID, revoked.ID} {
		if v := h.scheduledView(id); v.Campaign.Status != domain.CampaignCancelled || v.Schedule.NextAt != nil || v.Schedule.QueuedCount != 0 {
			t.Fatalf("unexpected schedule: %+v", v)
		}
	}
	if s := h.scheduledView(daily.ID).Schedule; s.QueuedCount != 0 || !s.NextAt.Equal(at.Add(48*time.Hour)) {
		t.Fatalf("worker replayed previous days: %+v", s)
	}
	h.pushClock.Advance(26 * time.Hour)
	h.tick()
	if s := h.scheduledView(daily.ID).Schedule; s.QueuedCount != 1 || !s.NextAt.Equal(at.Add(96*time.Hour)) {
		t.Fatalf("worker replayed backlog: %+v", s)
	}
	h.pushClock.Advance(72 * time.Hour)
	h.tick()
	if v := h.scheduledView(daily.ID); v.Campaign.Status != domain.CampaignCancelled || v.Schedule.QueuedCount != 1 {
		t.Fatalf("worker dispatched after the end day: %+v", v)
	}
}

func TestMarketingScheduleRetriesRespectDeadlineAndPublisherAccess(t *testing.T) {
	for _, kind := range []string{"once", "daily", "disabled"} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			user := h.signIn("recipient@example.com")
			h.mustRegister(installation(installID(3), "ios", fcmToken(3)), user.access)
			h.optInMarketing(user.access)
			draft := h.scheduleDraft("mkt:retry", domain.CategoryMarketing)
			ctx := context.Background()
			at, until := h.pushClock.Now().Add(time.Minute), ""
			if kind == "daily" {
				at = time.Date(2026, 3, 10, 23, 59, 40, 0, domain.MarketingLocation)
				until = "2026-03-10"
			}
			if _, _, err := h.notify.ScheduleCampaign(ctx, draft.ID, at, until, draft.CreatedBy); err != nil {
				t.Fatal(err)
			}
			h.pushClock.T = at
			if kind == "once" {
				h.pushClock.Advance(24*time.Hour - 20*time.Second)
			}
			h.push.respond(push.Result{Outcome: push.Retry, RetryAfter: time.Minute})
			h.tick()
			messages := h.push.messages()
			if len(messages) != 1 || messages[0].msg.Data["schedule_deadline"] != "" {
				t.Fatalf("unexpected send %+v", messages)
			}
			reason := notifications.SkipExpired
			if kind == "disabled" {
				if _, err := h.db.Writer().Exec("UPDATE admin_users SET is_active = 0 WHERE id = ?", draft.CreatedBy); err != nil {
					t.Fatal(err)
				}
				reason = "publisher_disabled"
			} else if messages[0].msg.TTL != 20*time.Second {
				t.Fatalf("wrong provider TTL: %v", messages[0].msg.TTL)
			}
			// Delivery backoff applies up to 20 percent jitter to Retry-After.
			h.pushClock.Advance(2 * time.Minute)
			h.tick()
			code := h.text("SELECT error_code FROM notification_deliveries WHERE campaign_id = ?", draft.ID)
			if len(h.push.messages()) != 1 || code != reason {
				t.Fatalf("retry escaped schedule: %d %s", len(h.push.messages()), code)
			}
		})
	}
}
