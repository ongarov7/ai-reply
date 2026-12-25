package repository

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

// PreparePush is the last barrier before provider I/O. Revalidate the claim,
// recipient, token, switches, campaign and consents under the same writer lock
// that publishes the inbox row. Never hold that lock over a network call.
func (s *Store) PreparePush(ctx context.Context, d ClaimedDelivery, n domain.Notification, owner, tokenHash string, clock traits.Clock, deadline time.Time) (domain.Notification, string, error) {
	var skip string
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		now := clock.Now()
		if deadline.Sub(now) < time.Second {
			skip = "expired"
			return nil
		}
		var permission string
		var preference sql.NullBool
		err := tx.QueryRowContext(ctx, `
            SELECT i.push_permission, p.enabled FROM notification_deliveries d
            JOIN app_installations i ON i.id=d.installation_id AND i.user_id=d.user_id
            JOIN users u ON u.id=d.user_id AND u.status='active' AND u.kind='account' AND u.deleted_at IS NULL
            LEFT JOIN notification_preferences p ON p.user_id=u.id AND p.category=?
            WHERE d.id=? AND d.status='sending' AND d.lease_owner=? AND d.lease_until>=?
              AND d.channel='push' AND d.user_id=? AND d.notification_id=? AND d.next_attempt_at<=?
              AND d.campaign_id IS ?
              AND i.id=? AND i.push_status='active' AND i.push_token_hash=? AND i.notifications_enabled=1`,
			n.Category, d.ID, owner, ms(now), d.UserID, n.ID, ms(now), nullText(d.CampaignID), d.InstallationID, tokenHash).Scan(&permission, &preference)
		if errors.Is(err, sql.ErrNoRows) {
			skip = "recipient_changed"
			return nil
		}
		if err != nil {
			return err
		}
		if !domain.PermissionAllowsAlerts(permission) {
			skip = "permission_denied"
			return nil
		}
		var prefs map[string]bool
		if preference.Valid {
			prefs = map[string]bool{n.Category: preference.Bool}
		}
		if !domain.CategoryEnabled(n.Category, prefs) {
			skip = "disabled_by_user"
			return nil
		}
		var giveaway bool
		if d.CampaignID != "" {
			giveaway, skip, err = campaignDispatchAccess(ctx, tx, d, n)
			if skip != "" || err != nil {
				return err
			}
		}
		// This legacy, separately gated offer is restricted to supported devices.
		// Never expose it through the cross-platform account API.
		if n.Type == domain.TypeWebTopupOffer {
			return nil
		}
		id := n.ID
		if d.CampaignID != "" {
			id = traits.NewID()
		}
		button := n.Data["button"]
		if n.Link == "" || !domain.ValidNotificationButton(button, n.Link) {
			button = ""
		}
		res, err := tx.ExecContext(ctx, `
            INSERT INTO notification_inbox
                (id,user_id,source_id,campaign_id,title,body,category,type,link,button,giveaway,created_at)
            VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
            ON CONFLICT DO NOTHING`,
			id, d.UserID, n.ID, nullText(d.CampaignID), n.Title, n.Body, n.Category, n.Type, n.Link, button, giveaway, ms(now))
		if err != nil {
			return err
		}
		if count, err := res.RowsAffected(); err != nil {
			return err
		} else if count == 1 {
			n.ID = id
		} else {
			// Retries and other devices must reuse the first public ID,
			// localized content and selected action.
			condition, key := "source_id=?", n.ID
			if d.CampaignID != "" {
				condition, key = "campaign_id=?", d.CampaignID
			}
			if err := tx.QueryRowContext(ctx, `SELECT id,title,body,link,button FROM notification_inbox
				WHERE user_id=? AND `+condition, d.UserID, key).Scan(&n.ID, &n.Title, &n.Body, &n.Link, &button); err != nil {
				return err
			}
		}
		// The batch cache shares the original Data map between workers.
		if button != n.Data["button"] {
			n.Data = maps.Clone(n.Data)
			if button == "" {
				delete(n.Data, "button")
			} else {
				if n.Data == nil {
					n.Data = make(map[string]string)
				}
				n.Data["button"] = button
			}
		}
		return nil
	})
	return n, skip, err
}

// Re-evaluate marketing visibility when listing, counting and reading. A
// withdrawn consent or hidden giveaway must also disable an old push link.
const inboxVisible = `b.user_id=? AND (b.category<>'marketing' OR EXISTS (
    SELECT 1 FROM users u JOIN notification_preferences p ON p.user_id=u.id
    WHERE u.id=b.user_id AND p.category='marketing' AND p.enabled=1
    AND (b.giveaway=0 OR (` + giveawayPushAllowed + `))))`

const inboxSelect = `SELECT b.id,b.title,b.body,b.category,b.type,b.link,b.button,b.created_at,b.read_at
    FROM notification_inbox b WHERE ` + inboxVisible

func scanInbox(row interface{ Scan(...any) error }) (domain.InboxItem, error) {
	var item domain.InboxItem
	var link string
	var created int64
	var read sql.NullInt64
	err := row.Scan(&item.ID, &item.Title, &item.Body, &item.Category, &item.Type, &link, &item.Button, &created, &read)
	if errors.Is(err, sql.ErrNoRows) {
		return item, domain.ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if link != "" {
		item.Link = &link
	}
	item.CreatedAt, item.ReadAt = timeFrom(created), timePtr(read)
	return item, nil
}

func (s *Store) InboxItem(ctx context.Context, userID, id string) (domain.InboxItem, error) {
	return scanInbox(s.db.Reader().QueryRowContext(ctx, inboxSelect+` AND b.id=?`, userID, id))
}

func unreadCount(ctx context.Context, tx *sql.Tx, userID string) (int, error) {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_inbox b WHERE `+inboxVisible+` AND b.read_at IS NULL`, userID).Scan(&count)
	return count, err
}

// Inbox lists one consistent snapshot. A cursor names an account-local row,
// never an OFFSET, timestamp, or public global sequence number.
func (s *Store) Inbox(ctx context.Context, userID, beforeID string, limit int) ([]domain.InboxItem, int, error) {
	tx, err := s.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	query, args := inboxSelect, []any{userID}
	if beforeID != "" {
		var seq int64
		// The cursor stays usable after a marketing opt-out hid the boundary.
		err := tx.QueryRowContext(ctx, `SELECT seq FROM notification_inbox WHERE user_id=? AND id=?`, userID, beforeID).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, domain.InvalidField("cursor", "invalid")
		}
		if err != nil {
			return nil, 0, err
		}
		query += ` AND b.seq<?`
		args = append(args, seq)
	}
	rows, err := tx.QueryContext(ctx, query+` ORDER BY b.seq DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.InboxItem, 0, limit)
	for rows.Next() {
		item, err := scanInbox(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	count, err := unreadCount(ctx, tx, userID)
	if err != nil {
		return nil, 0, err
	}
	return items, count, tx.Commit()
}

// ReadInbox resolves the boundary, writes and returns the remaining count
// in one transaction. A message published at the same millisecond after
// the client loaded its page has a larger sequence and stays unread.
func (s *Store) ReadInbox(ctx context.Context, userID, id string, through bool, at time.Time) (int, error) {
	var count int
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		var seq int64
		err := tx.QueryRowContext(ctx, `SELECT b.seq FROM notification_inbox b WHERE `+inboxVisible+` AND b.id=?`, userID, id).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		boundary := "b.seq=?"
		if through {
			boundary = "b.seq<=?"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE notification_inbox AS b SET read_at=MAX(created_at,?)
            WHERE `+inboxVisible+` AND b.read_at IS NULL AND `+boundary, ms(at), userID, seq); err != nil {
			return err
		}
		count, err = unreadCount(ctx, tx, userID)
		return err
	})
	return count, err
}

func (s *Store) DeleteOldInbox(ctx context.Context, cutoff time.Time, batch int) (int64, error) {
	return s.deleteInBatches(ctx, `DELETE FROM notification_inbox WHERE seq IN (
        SELECT seq FROM notification_inbox WHERE created_at < ? LIMIT ?)`, cutoff, batch)
}
