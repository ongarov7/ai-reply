-- The original campaign holds the schedule until its final send. Every earlier
-- occurrence gets its own ordinary campaign, audience snapshot and report.
ALTER TABLE notification_campaigns ADD COLUMN schedule_first_at INTEGER;
ALTER TABLE notification_campaigns ADD COLUMN schedule_next_at INTEGER;
ALTER TABLE notification_campaigns ADD COLUMN schedule_daily_until TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_campaigns ADD COLUMN schedule_last_at INTEGER;
ALTER TABLE notification_campaigns ADD COLUMN schedule_last_campaign_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_campaigns ADD COLUMN schedule_queued_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notification_campaigns ADD COLUMN schedule_parent_id TEXT;
ALTER TABLE notification_campaigns ADD COLUMN schedule_set_by TEXT;

CREATE INDEX idx_marketing_schedule_due ON notification_campaigns(schedule_next_at, id)
    WHERE status = 'scheduled';
CREATE INDEX idx_marketing_schedule_children ON notification_campaigns(schedule_parent_id)
    WHERE schedule_parent_id IS NOT NULL;
