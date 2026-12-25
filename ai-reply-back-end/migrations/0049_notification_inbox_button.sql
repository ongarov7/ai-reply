-- Preserve the action selected for each published snapshot. Earlier inbox
-- messages keep their existing link and never acquire a new notification action.
ALTER TABLE notification_inbox ADD COLUMN button TEXT NOT NULL DEFAULT ''
    CHECK (button IN ('', 'open', 'pro', 'subscribe', 'details', 'rules'));
