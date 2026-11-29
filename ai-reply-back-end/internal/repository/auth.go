package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

// OTPRecord — жіберілген кодтың жазбасы (код тек хэш түрінде).
type OTPRecord struct {
	ID             string
	Kind           string
	Value          string
	Purpose        string
	Channel        string
	CodeHash       string
	Attempts       int
	MaxAttempts    int
	ExpiresAt      time.Time
	ConsumedAt     *time.Time
	ConsumedReason string
	CreatedAt      time.Time
}

// ---------------------------------------------------------------- refresh

// RefreshToken — сақталатын refresh жазбасы (ашық мән емес, SHA-256 хэші).
type RefreshToken struct {
	InstallationIdentity string
	ID                   string
	UserID               string
	DeviceID             string
	FamilyID             string
	TokenHash            string
	IssuedAt             time.Time
	ExpiresAt            time.Time
	RevokedAt            *time.Time
	Reason               string
	UserAgent            string
}

// CreateRefreshToken — жаңа сессия немесе ротация нәтижесі.
func (s *Store) CreateRefreshToken(ctx context.Context, t RefreshToken) (RefreshToken, error) {
	if t.ID == "" {
		t.ID = traits.NewID()
	}
	if t.FamilyID == "" {
		t.FamilyID = t.ID
	}
	t.IssuedAt = time.Now().UTC()
	_, err := s.db.Writer().ExecContext(ctx, `
		INSERT INTO refresh_tokens (id, user_id, device_id, family_id, token_hash, issued_at,
		                            expires_at, user_agent, installation_identity)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		t.ID, t.UserID, nullText(t.DeviceID), t.FamilyID, t.TokenHash, ms(t.IssuedAt),
		ms(t.ExpiresAt), t.UserAgent, t.InstallationIdentity)
	return t, err
}

// RefreshTokenByHash — берілген токенді табу.
func (s *Store) RefreshTokenByHash(ctx context.Context, hash string) (RefreshToken, error) {
	var (
		t       RefreshToken
		device  sql.NullString
		issued  int64
		expires int64
		revoked sql.NullInt64
	)
	err := s.db.Reader().QueryRowContext(ctx, `
		SELECT id, user_id, device_id, family_id, token_hash, issued_at, expires_at, revoked_at,
		       revoked_reason, user_agent, installation_identity
		FROM refresh_tokens WHERE token_hash = ?`, hash).
		Scan(&t.ID, &t.UserID, &device, &t.FamilyID, &t.TokenHash, &issued, &expires, &revoked,
			&t.Reason, &t.UserAgent, &t.InstallationIdentity)
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshToken{}, domain.ErrNotFound
	}
	if err != nil {
		return RefreshToken{}, err
	}
	t.DeviceID = text(device)
	t.IssuedAt, t.ExpiresAt, t.RevokedAt = timeFrom(issued), timeFrom(expires), timePtr(revoked)
	return t, nil
}

// RotateRefreshToken — ескіні жабады, жаңасын байланыстырады (бір транзакцияда).
func (s *Store) RotateRefreshToken(ctx context.Context, oldID string, next RefreshToken) (RefreshToken, error) {
	if next.ID == "" {
		next.ID = traits.NewID()
	}
	next.IssuedAt = time.Now().UTC()
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE refresh_tokens SET revoked_at = ?, revoked_reason = 'rotated', replaced_by = ?
			WHERE id = ? AND revoked_at IS NULL`, ms(next.IssuedAt), next.ID, oldID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.ErrUnauthorized
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO refresh_tokens (id, user_id, device_id, family_id, token_hash, issued_at,
			                            expires_at, user_agent, installation_identity)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			next.ID, next.UserID, nullText(next.DeviceID), next.FamilyID, next.TokenHash,
			ms(next.IssuedAt), ms(next.ExpiresAt), next.UserAgent, next.InstallationIdentity)
		return err
	})
	return next, err
}

// RotateUnusedSuccessor — the answer to a refresh was lost and the client retried with the
// token rotated moments ago (at or after since): if nobody has used that rotation's
// successor yet, the successor is rotated in its place, all in one transaction.
// ErrUnauthorized when the successor is gone or already used: that is real reuse.
func (s *Store) RotateUnusedSuccessor(ctx context.Context, rotatedID string, since time.Time, next RefreshToken) (RefreshToken, error) {
	if next.ID == "" {
		next.ID = traits.NewID()
	}
	next.IssuedAt = time.Now().UTC()
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		var successor string
		err := tx.QueryRowContext(ctx, `
			SELECT coalesce(replaced_by,'') FROM refresh_tokens
			WHERE id = ? AND revoked_reason = 'rotated' AND revoked_at >= ?`, rotatedID, ms(since)).Scan(&successor)
		if errors.Is(err, sql.ErrNoRows) || err == nil && successor == "" {
			return domain.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE refresh_tokens SET revoked_at = ?, revoked_reason = 'rotated', replaced_by = ?
			WHERE id = ? AND revoked_at IS NULL`, ms(next.IssuedAt), next.ID, successor)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.ErrUnauthorized
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO refresh_tokens (id, user_id, device_id, family_id, token_hash, issued_at,
			                            expires_at, user_agent, installation_identity)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			next.ID, next.UserID, nullText(next.DeviceID), next.FamilyID, next.TokenHash,
			ms(next.IssuedAt), ms(next.ExpiresAt), next.UserAgent, next.InstallationIdentity)
		return err
	})
	return next, err
}

// RevokeFamily — бүкіл тізбекті жабады: қайта пайдалану анықталғанда және шығуда.
func (s *Store) RevokeFamily(ctx context.Context, familyID, reason string) error {
	_, err := s.db.Writer().ExecContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = ?, revoked_reason = ? WHERE family_id = ? AND revoked_at IS NULL`,
		ms(time.Now()), reason, familyID)
	return err
}

// RevokeUserSessions — әкімшінің «барлық сессияны жабу» әрекеті.
func (s *Store) RevokeUserSessions(ctx context.Context, userID, reason string) (int64, error) {
	res, err := s.db.Writer().ExecContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = ?, revoked_reason = ? WHERE user_id = ? AND revoked_at IS NULL`,
		ms(time.Now()), reason, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ActiveSessions — қолданушының ашық сессиялары.
func (s *Store) ActiveSessions(ctx context.Context, userID string) ([]RefreshToken, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
		SELECT id, user_id, device_id, family_id, token_hash, issued_at, expires_at, revoked_at,
		       revoked_reason, user_agent, installation_identity
		FROM refresh_tokens WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?
		ORDER BY issued_at DESC`, userID, ms(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RefreshToken
	for rows.Next() {
		var (
			t       RefreshToken
			device  sql.NullString
			issued  int64
			expires int64
			revoked sql.NullInt64
		)
		if err := rows.Scan(&t.ID, &t.UserID, &device, &t.FamilyID, &t.TokenHash, &issued, &expires,
			&revoked, &t.Reason, &t.UserAgent, &t.InstallationIdentity); err != nil {
			return nil, err
		}
		t.DeviceID = text(device)
		t.IssuedAt, t.ExpiresAt, t.RevokedAt = timeFrom(issued), timeFrom(expires), timePtr(revoked)
		out = append(out, t)
	}
	return out, rows.Err()
}
