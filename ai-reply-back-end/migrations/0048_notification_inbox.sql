-- A localized campaign template in notifications is shared by many users.
-- Its public nid must instead identify one recipient and one occurrence.
-- Sequence is commit order, including equal timestamps across workers.
CREATE TABLE notification_inbox (
    seq         INTEGER PRIMARY KEY AUTOINCREMENT,
    id          TEXT NOT NULL UNIQUE,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source_id   TEXT NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    campaign_id TEXT REFERENCES notification_campaigns(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL,
    category    TEXT NOT NULL,
    type        TEXT NOT NULL,
    link        TEXT NOT NULL,
    giveaway    INTEGER NOT NULL DEFAULT 0 CHECK(giveaway IN (0,1)),
    created_at  INTEGER NOT NULL,
    read_at     INTEGER,
    UNIQUE(source_id, user_id),
    UNIQUE(campaign_id, user_id)
);
CREATE INDEX idx_inbox_page ON notification_inbox(user_id, seq DESC);
CREATE INDEX idx_inbox_unread ON notification_inbox(user_id, seq) WHERE read_at IS NULL;
CREATE INDEX idx_inbox_retention ON notification_inbox(created_at);

-- The counter survives pruning the inbox or an account. A delivery opening
-- and a recipient reading are separate events. An import triggers neither.
ALTER TABLE notification_campaigns ADD COLUMN inbox_reads INTEGER NOT NULL DEFAULT 0;
CREATE TRIGGER notification_inbox_first_read
AFTER UPDATE OF read_at ON notification_inbox
WHEN OLD.read_at IS NULL AND NEW.read_at IS NOT NULL AND NEW.campaign_id IS NOT NULL
BEGIN
    UPDATE notification_campaigns SET inbox_reads = inbox_reads + 1
    WHERE id = NEW.campaign_id;
END;

-- Before 0048 only individual service events had a recipient-specific nid.
-- Require proof of an accepted push to that account. No audience replay, mail,
-- skipped devices, campaigns with shared IDs or new unread badges on upgrade.
INSERT INTO notification_inbox
    (id,user_id,source_id,title,body,category,type,link,created_at,read_at)
SELECT n.id,n.user_id,n.id,n.title,n.body,n.category,n.type,n.link,
       MIN(d.sent_at),COALESCE(MIN(d.opened_at), MIN(d.sent_at))
FROM notifications n
JOIN notification_deliveries d ON d.notification_id=n.id AND d.user_id=n.user_id
JOIN users u ON u.id=n.user_id AND u.status='active' AND u.kind='account' AND u.deleted_at IS NULL
WHERE n.campaign_id IS NULL AND n.category <> 'marketing'
  AND n.type NOT IN ('campaign','web_topup_offer','iap_pack_receipt','iap_monthly_receipt','iap_yearly_receipt')
  AND d.channel='push' AND d.status='provider_accepted' AND d.sent_at IS NOT NULL
  AND d.campaign_id IS NULL AND d.installation_id IS NOT NULL
GROUP BY n.id
ORDER BY MIN(d.sent_at), n.id;
