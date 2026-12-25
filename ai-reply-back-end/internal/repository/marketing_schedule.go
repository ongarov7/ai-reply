package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

const activePublishers = `(SELECT id FROM admin_users WHERE is_active = 1 AND role IN ('admin','marketer'))`

const scheduleAuthorized = `created_by IN ` + activePublishers + ` AND schedule_set_by IN ` + activePublishers

// ScheduleCampaign competes with an immediate send or cancellation on the
// same draft. Only one of these operations can win.
func (s *Store) ScheduleCampaign(ctx context.Context, id, actorID string, at time.Time, until string, now time.Time) (bool, error) {
	res, err := s.db.Writer().ExecContext(ctx, `
		UPDATE notification_campaigns SET status = 'scheduled', schedule_first_at = ?,
			schedule_next_at = ?, schedule_daily_until = ?, updated_at = ?, schedule_set_by = ?
		WHERE id = ? AND status = 'draft' AND category = 'marketing'
			AND notification_type = 'campaign' AND created_by IN `+activePublishers+` AND ? IN `+activePublishers,
		ms(at), ms(at), until, ms(now), actorID, id, actorID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) DueCampaigns(ctx context.Context, now time.Time, limit int) ([]domain.Campaign, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+campaignColumns+`
		FROM notification_campaigns WHERE status = 'scheduled' AND schedule_next_at <= ?
		ORDER BY schedule_next_at, id LIMIT ?`, ms(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var due []domain.Campaign
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		due = append(due, c)
	}
	return due, rows.Err()
}

// ScheduleStep describes what to do after downtime as well as an ordinary
// dispatch. Without Send we either skip to NextAt or close an expired series.
type ScheduleStep struct {
	Send     bool
	NextAt   *time.Time
	Deadline time.Time
}

// AdvanceCampaign checks the expected occurrence under BEGIN IMMEDIATE. The
// next deadline and the outbox snapshot commit together, so another worker
// (or a restart) cannot queue a second copy or lose an occurrence.
func (s *Store) AdvanceCampaign(ctx context.Context, c domain.Campaign, step ScheduleStep, q AudienceQuery, texts map[string]domain.LocalizedText) (string, error) {
	var queuedID string
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		var authorized bool
		err := tx.QueryRowContext(ctx, `SELECT `+scheduleAuthorized+` FROM notification_campaigns
			WHERE id = ? AND status = 'scheduled' AND schedule_next_at = ? AND updated_at = ?
			AND category = 'marketing' AND notification_type = 'campaign'`,
			c.ID, msPtr(c.Schedule.NextAt), ms(c.UpdatedAt)).Scan(&authorized)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // already advanced, cancelled, or the audience was redacted
		}
		if err != nil {
			return err
		}
		now := ms(q.Now)
		if !authorized || (!step.Send && step.NextAt == nil) {
			if _, err := tx.ExecContext(ctx, `UPDATE notification_campaigns SET status = 'cancelled',
				schedule_next_at = NULL, cancelled_at = ?, updated_at = ? WHERE id = ?`, now, now, c.ID); err != nil {
				return err
			}
			return cancelPendingDeliveries(ctx, tx, c.ID, q.Now)
		}
		if !step.Send {
			_, err := tx.ExecContext(ctx, `UPDATE notification_campaigns SET schedule_next_at = ?, updated_at = ?
				WHERE id = ?`, msPtr(step.NextAt), now, c.ID)
			return err
		}
		queuedID = c.ID
		if step.NextAt != nil {
			// A separate campaign gives each intermediate send a normal history,
			// delivery report and cancellation path. Copy the live filter, never
			// email addresses from an earlier snapshot or from an old job payload.
			queuedID = traits.NewID()
			_, err := tx.ExecContext(ctx, `
				INSERT INTO notification_campaigns
					(id, title, body, audience, status, created_by, created_at, updated_at, queued_at,
					name, category, link, data, audience_filter, content, fallback_locale,
					idempotency_key, notification_type, schedule_parent_id, schedule_set_by)
				SELECT ?, title, body, audience, 'queued', created_by, ?, ?, ?,
					name, category, link, data, audience_filter, content, fallback_locale,
					?, notification_type, id, schedule_set_by
				FROM notification_campaigns WHERE id = ?`,
				queuedID, now, now, now, "mkt:daily:"+queuedID, c.ID)
			if err != nil {
				return err
			}
		}
		// A one-off and the final daily send retain the original ID.
		if _, err := tx.ExecContext(ctx, `UPDATE notification_campaigns SET
			status = CASE WHEN id = ? THEN 'queued' ELSE 'scheduled' END,
			queued_at = CASE WHEN id = ? THEN ? END, updated_at = ?,
			schedule_next_at = ?, schedule_last_at = ?, schedule_last_campaign_id = ?,
			schedule_queued_count = schedule_queued_count + 1
			WHERE id = ?`, queuedID, queuedID, now, now, msPtr(step.NextAt), now, queuedID, c.ID); err != nil {
			return err
		}
		c.ID = queuedID
		_, _, err = snapshotCampaign(ctx, tx, c, q, texts, step.Deadline)
		return err
	})
	if err != nil {
		return "", err
	}
	return queuedID, nil
}

// Validate publisher, schedule, campaign metadata and optional giveaway
// consent inside the transaction which publishes the recipient's message.
func campaignDispatchAccess(ctx context.Context, tx *sql.Tx, d ClaimedDelivery, n domain.Notification) (bool, string, error) {
	var publisher, giveaway, allowed bool
	err := tx.QueryRowContext(ctx, `SELECT
		c.status='processing' AND c.category=? AND c.link=? AND c.data=?
		AND c.created_by IN `+activePublishers+`
		AND ((c.schedule_first_at IS NULL AND c.schedule_parent_id IS NULL)
		    OR c.schedule_set_by IN `+activePublishers+`),
		COALESCE(json_type(c.audience_filter,'$.giveaway'),'false')='true',
		CASE COALESCE(json_type(c.audience_filter,'$.giveaway'),'false')
			WHEN 'false' THEN 1
			WHEN 'true' THEN c.category='marketing' AND `+giveawayPushAllowed+`
			ELSE 0 END
		FROM notification_campaigns c JOIN users u ON u.id=? WHERE c.id=?`,
		n.Category, n.Link, encodeData(n.Data), d.UserID, d.CampaignID).Scan(&publisher, &giveaway, &allowed)
	if err != nil {
		return false, "", err
	}
	if !publisher {
		return false, "publisher_disabled", nil
	}
	if !allowed {
		return false, "disabled_by_user", nil
	}
	return giveaway, "", nil
}
