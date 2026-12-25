package marketing

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// Consent is independent from both purchase and notification permissions.
const Version = "2026-12-25"

var start = time.Date(2026, 12, 25, 0, 0, 0, 0, domain.MarketingLocation)

func Draw(stage int) time.Time {
	return time.Date(2027, 1, 3+(stage-1)*7, 0, 0, 0, 0, domain.MarketingLocation)
}

func EnrollmentOpen(now time.Time) bool { return !now.Before(start) && now.Before(Draw(10)) }

type Consent struct {
	Published bool   `json:"published"`
	Push      bool   `json:"push"`
	Active    bool   `json:"active"`
	Accepted  bool   `json:"accepted"`
	Version   string `json:"version"`
}

func (s *Service) Consent(ctx context.Context, id string, accept bool, now time.Time) (Consent, error) {
	state := Consent{Version: Version}
	if accept && !EnrollmentOpen(now) {
		return state, domain.ErrConflict
	}
	if !accept {
		// Opening the account page should not acquire SQLite's writer lock.
		err := s.db.Reader().QueryRowContext(ctx, `SELECT
			EXISTS(SELECT 1 FROM marketing_page WHERE id=1 AND published=1),
			EXISTS(SELECT 1 FROM giveaway_consents WHERE user_id=? AND version=?),
      EXISTS(SELECT 1 FROM giveaway_push_consents WHERE user_id=? AND opted_in=1)`,
			id, Version, id).Scan(&state.Published, &state.Accepted, &state.Push)
		state.Active = state.Published && EnrollmentOpen(now)
		state.Accepted = state.Active && state.Accepted
		return state, err
	}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT published FROM marketing_page WHERE id=1").Scan(&state.Active)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !state.Active {
			return domain.ErrConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO giveaway_consents(user_id,accepted_at,version)
			VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET version=excluded.version,
			accepted_at=excluded.accepted_at WHERE giveaway_consents.version<>excluded.version`,
			id, now.UnixMilli(), Version)
		if err != nil {
			return err
		}
		state.Accepted, state.Published = true, true
		return tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM giveaway_push_consents WHERE user_id=? AND opted_in=1)", id).Scan(&state.Push)
	})
	return state, err
}

// The organizer still checks identity, residence, and Play payment details
// (the stored Google subscription does not identify free trials).
func (s *Service) Candidates(ctx context.Context, stage int, now time.Time) ([]int64, error) {
	return candidates(ctx, s.db.Reader(), stage, now)
}

type candidateQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// The first qualifying order is checked independently of the current paid
// period. A renewal on draw day must not move a valid enrollment past cutoff.
func candidates(ctx context.Context, q candidateQuery, stage int, now time.Time) ([]int64, error) {
	if stage < 1 || stage > 10 {
		return nil, domain.InvalidField("stage", "1-10")
	}
	cutoff := Draw(stage)
	if now.Before(cutoff) {
		cutoff = now
	}
	rows, err := q.QueryContext(ctx, `WITH eligible(user_id) AS (
 SELECT a.user_id FROM apple_subscriptions a
 JOIN plans p ON p.id=a.plan_id
 JOIN iap_purchases current ON current.provider='app_store' AND current.transaction_id=a.transaction_id
 WHERE a.environment=:prod AND a.revoked_at IS NULL AND a.expires_at>:now AND a.purchased_at<=:now
 AND p.code IN ('pro_monthly','pro_yearly') AND current.user_id=a.user_id
 AND current.status='granted' AND current.environment=:prod AND current.revoked_at IS NULL AND current.price_milliunits>0
 AND EXISTS (SELECT 1 FROM iap_purchases first WHERE first.provider='app_store' AND first.user_id=a.user_id
   AND first.original_transaction_id=a.original_transaction_id AND first.environment=:prod
   AND first.product_code IN ('pro_monthly','pro_yearly') AND first.status='granted'
   AND first.revoked_at IS NULL AND first.price_milliunits>0
   AND first.purchased_at>=:start AND first.purchased_at<:cutoff)
 AND NOT EXISTS (SELECT 1 FROM iap_purchases old WHERE old.provider='app_store' AND old.user_id=a.user_id
   AND old.original_transaction_id=a.original_transaction_id AND old.environment=:prod
   AND old.product_code IN ('pro_monthly','pro_yearly') AND old.price_milliunits>0 AND old.purchased_at<:start)
 UNION
 SELECT g.user_id FROM google_subscriptions g JOIN plans p ON p.id=g.plan_id
 WHERE g.environment=:prod AND g.revoked_at IS NULL AND g.superseded_by=''
 AND g.started_at>=:start AND g.started_at<:cutoff AND g.expires_at>:now
 AND g.state IN (:active,:canceled) AND p.code IN ('pro_monthly','pro_yearly')
 AND EXISTS (SELECT 1 FROM iap_purchases paid WHERE paid.user_id=g.user_id AND paid.provider='google_play'
   AND paid.original_transaction_id=g.token_hash AND paid.environment=:prod
   AND paid.status='granted' AND paid.revoked_at IS NULL AND paid.order_id<>''
   AND paid.product_code IN ('pro_monthly','pro_yearly') AND paid.purchased_at>=:start AND paid.purchased_at<:cutoff)
 UNION
 SELECT b.user_id FROM bcc_subscription_periods t JOIN bcc_subscriptions b ON t.subscription_id=b.id
 JOIN plans p ON p.id=b.plan_id JOIN billing_orders paid ON paid.id=t.order_id
 JOIN bcc_subscription_periods initial ON initial.order_id=b.root_order_id
 JOIN billing_orders root ON root.id=b.root_order_id
 WHERE b.environment='production' AND t.revoked_at IS NULL AND t.starts_at<=:now AND t.expires_at>:now
 AND p.code IN ('pro_monthly','pro_yearly') AND paid.environment='production' AND paid.status='succeeded'
 AND root.environment='production' AND root.status='succeeded' AND initial.revoked_at IS NULL
 AND initial.starts_at>=:start AND initial.starts_at<:cutoff
 )
 SELECT c.number FROM giveaway_consents c JOIN users u ON u.id=c.user_id
 WHERE u.deleted_at IS NULL AND u.status='active' AND u.kind='account'
 AND c.version=:version AND c.accepted_at>=:start AND c.accepted_at<:cutoff
 AND c.user_id IN (SELECT user_id FROM eligible)
 AND NOT EXISTS (SELECT 1 FROM giveaway_winners w WHERE w.number=c.number)
 ORDER BY c.number`,
		sql.Named("version", Version), sql.Named("start", start.UnixMilli()), sql.Named("cutoff", cutoff.UnixMilli()),
		sql.Named("now", now.UnixMilli()), sql.Named("prod", domain.EnvironmentProduction), sql.Named("active", domain.GoogleSubActive), sql.Named("canceled", domain.GoogleSubCanceled))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// SetGiveawayPush changes only the permission for news about this promotion.
// The app's general marketing opt-in remains mandatory and is never changed here.
func (s *Service) SetGiveawayPush(ctx context.Context, id string, enabled bool, now time.Time) error {
	res, err := s.db.Writer().ExecContext(ctx, `INSERT INTO giveaway_push_consents(user_id,opted_in,updated_at)
		SELECT ?,?,? WHERE ?=0 OR EXISTS(SELECT 1 FROM marketing_page WHERE id=1 AND published=1)
		ON CONFLICT(user_id) DO UPDATE SET opted_in=excluded.opted_in, updated_at=excluded.updated_at`, id, enabled, now.UnixMilli(), enabled)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return domain.ErrConflict
	}
	return err
}
