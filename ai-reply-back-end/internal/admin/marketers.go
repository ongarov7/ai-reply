package admin

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// CanViewDownloads shares aggregate metrics with one marketing account.
// A matching address never substitutes for an active staff session and role.
func (s *Service) CanViewDownloads(actor domain.AdminUser) bool {
	return actor.IsActive && (actor.Role == AdminRole ||
		(actor.Role == MarketerRole && actor.Email != "" && strings.EqualFold(actor.Email, s.cfg.Admin.DownloadsEmail)))
}

func marketerPassword(password string) (string, error) {
	size := utf8.RuneCountInString(password)
	if size < 16 || size > 128 || strings.TrimSpace(password) == "" || strings.IndexFunc(password, unicode.IsControl) >= 0 {
		return "", domain.InvalidField("password", "16-128 characters without control characters")
	}
	return auth.HashPassword(password)
}

func marketerAudit(actor domain.AdminUser, ip, action string) domain.AuditEntry {
	return domain.AuditEntry{AdminID: actor.ID, AdminEmail: actor.Email, IP: ip,
		Action: action, EntityType: "admin_user"}
}

func (s *Service) Marketers(ctx context.Context, actor domain.AdminUser) ([]domain.AdminUser, error) {
	if !actor.IsActive || actor.Role != AdminRole {
		return nil, domain.ErrUnauthorized
	}
	return s.repo.Marketers(ctx)
}

func (s *Service) CreateMarketer(ctx context.Context, actor domain.AdminUser, ip, email, name, password string) (string, error) {
	if !actor.IsActive || actor.Role != AdminRole {
		return "", domain.ErrUnauthorized
	}
	address, err := auth.NormalizeEmail(email)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", domain.InvalidField("name", "maximum 80 characters without control characters")
	}
	hash, err := marketerPassword(password)
	if err != nil {
		return "", err
	}
	return s.repo.CreateMarketer(ctx, domain.AdminUser{Email: address, Name: name, PasswordHash: hash},
		marketerAudit(actor, ip, "marketer.created"))
}

func (s *Service) ResetMarketerPassword(ctx context.Context, actor domain.AdminUser, ip, id, password string) error {
	if !actor.IsActive || actor.Role != AdminRole {
		return domain.ErrUnauthorized
	}
	hash, err := marketerPassword(password)
	if err != nil {
		return err
	}
	return s.repo.UpdateMarketer(ctx, id, hash, nil, marketerAudit(actor, ip, "marketer.password_reset"))
}

func (s *Service) SetMarketerStatus(ctx context.Context, actor domain.AdminUser, ip, id string, active bool) error {
	if !actor.IsActive || actor.Role != AdminRole {
		return domain.ErrUnauthorized
	}
	action := "marketer.disabled"
	if active {
		action = "marketer.enabled"
	}
	return s.repo.UpdateMarketer(ctx, id, "", &active, marketerAudit(actor, ip, action))
}
