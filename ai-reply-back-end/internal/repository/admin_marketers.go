package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// Marketers never selects password hashes or administrator accounts.
func (s *Store) Marketers(ctx context.Context) ([]domain.AdminUser, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
		SELECT id, email, name, is_active, created_at, last_login_at
		FROM admin_users WHERE role = 'marketer' ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []domain.AdminUser
	for rows.Next() {
		var account domain.AdminUser
		var created int64
		var last sql.NullInt64
		if err := rows.Scan(&account.ID, &account.Email, &account.Name, &account.IsActive, &created, &last); err != nil {
			return nil, err
		}
		account.CreatedAt, account.LastLoginAt = timeFrom(created), timePtr(last)
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (s *Store) CreateMarketer(ctx context.Context, account domain.AdminUser, audit domain.AuditEntry) (string, error) {
	account.Role = "marketer"
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		created, err := createAdmin(ctx, tx, account)
		if err != nil {
			return err
		}
		audit.EntityID = created.ID
		return writeAudit(ctx, tx, audit)
	})
	return audit.EntityID, err
}

// UpdateMarketer atomically applies one access change and records the audit
// entry. The role condition prevents targeting a full administrator by ID.
func (s *Store) UpdateMarketer(ctx context.Context, id, hash string, active *bool, audit domain.AuditEntry) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		var result sql.Result
		var err error
		now := ms(time.Now())
		switch {
		case active != nil && hash == "":
			result, err = tx.ExecContext(ctx, `UPDATE admin_users SET is_active = ?, updated_at = ?
				WHERE id = ? AND role = 'marketer'`, boolInt(*active), now, id)
		case active == nil && hash != "":
			result, err = tx.ExecContext(ctx, `UPDATE admin_users SET password_hash = ?, updated_at = ?
				WHERE id = ? AND role = 'marketer'`, hash, now, id)
		default:
			return domain.ErrInvalidRequest
		}
		if err := affected(result, err); err != nil {
			return err
		}
		if active == nil || !*active {
			revoked, err := revokeAdminSessions(ctx, tx, id)
			if err != nil {
				return err
			}
			audit.Metadata = map[string]any{"sessions_revoked": revoked}
		}
		audit.EntityID = id
		return writeAudit(ctx, tx, audit)
	})
}
