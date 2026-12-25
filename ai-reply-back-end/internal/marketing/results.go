package marketing

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

func (s *Service) Winners(ctx context.Context) (map[int]int64, error) {
	rows, err := s.db.Reader().QueryContext(ctx, "SELECT stage,number FROM giveaway_winners ORDER BY stage")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]int64{}
	for rows.Next() {
		var stage int
		var number int64
		if err := rows.Scan(&stage, &number); err != nil {
			return nil, err
		}
		out[stage] = number
	}
	return out, rows.Err()
}

// SetWinner records an organizer-verified result. It never draws, contacts or pays
// anyone. A correction requires the old number, so a stale tab cannot overwrite it.
func (s *Service) SetWinner(ctx context.Context, stage int, previous, number int64, now time.Time) error {
	if stage < 1 || stage > 10 || now.Before(Draw(stage)) || previous < 0 || number < 0 || previous == number {
		return domain.InvalidField("winner", "invalid")
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		var current int64
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(number),0) FROM giveaway_winners WHERE stage=?", stage).Scan(&current); err != nil {
			return err
		}
		if current != previous {
			return domain.ErrConflict
		}
		if number == 0 {
			_, err := tx.ExecContext(ctx, "DELETE FROM giveaway_winners WHERE stage=? AND number=?", stage, previous)
			return err
		}
		eligible, err := candidates(ctx, tx, stage, now)
		if err != nil {
			return err
		}
		if !slices.Contains(eligible, number) {
			return domain.InvalidField("winner", "not eligible")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO giveaway_winners(stage,number,recorded_at) VALUES(?,?,?)
   ON CONFLICT(stage) DO UPDATE SET number=excluded.number,recorded_at=excluded.recorded_at`, stage, number, now.UnixMilli())
		return err
	})
}

// WinnerAccount is used only by the full admin, never by the public or marketer views.
func (s *Service) WinnerAccount(ctx context.Context, stage int, number int64) (string, error) {
	var id string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT c.user_id FROM giveaway_consents c JOIN giveaway_winners w ON w.number=c.number WHERE w.stage=? AND w.number=?`, stage, number).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}
