package auth

import (
	"context"
	"errors"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/repository"
)

func (s *Service) checkOTPRequest(ctx context.Context, kind, value string, now time.Time, cooldown time.Duration) error {
	if cooldown > 0 {
		record, err := s.repo.LatestOTP(ctx, kind, value)
		switch {
		case err == nil && record.ConsumedReason != domain.OTPReasonDeliveryFailed:
			if wait := record.CreatedAt.Add(cooldown).Sub(now); wait > 0 {
				return domain.RetryAfter(domain.ErrOTPCooldown, wait)
			}
		case err != nil && !errors.Is(err, domain.ErrNotFound):
			return err
		}
	}
	if err := s.checkOTPQuota(ctx, kind, value, now); err != nil {
		return err
	}
	return s.checkOTPFailures(ctx, kind, value, now)
}

// checkOTPQuota — бір идентификаторға сағаттық және тәуліктік шек.
//
// Counted from the codes table, so the limits survive a restart and hold no
// matter how many IPs the requests come from. With four digits and five
// attempts per code, these limits are what keep guessing impractical.
func (s *Service) checkOTPQuota(ctx context.Context, kind, value string, now time.Time) error {
	issued, err := s.repo.OTPIssuedSince(ctx, kind, value, now.Add(-24*time.Hour))
	if err != nil {
		return err
	}
	if limit := s.cfg.OTPRequestsPerDay; limit > 0 && len(issued) >= limit {
		oldest := issued[len(issued)-limit]
		return domain.RetryAfter(domain.ErrRateLimited, oldest.Add(24*time.Hour).Sub(now))
	}
	hourAgo := now.Add(-time.Hour)
	var lastHour []time.Time
	for _, at := range issued {
		if at.After(hourAgo) {
			lastHour = append(lastHour, at)
		}
	}
	if limit := s.cfg.OTPRequestsPerHour; limit > 0 && len(lastHour) >= limit {
		oldest := lastHour[len(lastHour)-limit]
		return domain.RetryAfter(domain.ErrRateLimited, oldest.Add(time.Hour).Sub(now))
	}
	return nil
}

// checkOTPFailures — бір идентификаторға тәулігіне қате код енгізу шегі (OTP_MAX_FAILED_PER_DAY).
//
// The attempt limit stops guessing one code; this stops guessing across many:
// four digits and a fresh code every half a minute would otherwise add up.
// Counted from the codes table, like the issue caps, so it holds across IPs
// and restarts. The wait lasts until enough of the oldest failures leave the
// 24-hour window.
func (s *Service) checkOTPFailures(ctx context.Context, kind, value string, now time.Time) error {
	limit := s.cfg.OTPMaxFailedPerDay
	if limit <= 0 {
		return nil
	}
	failures, err := s.repo.OTPFailuresSince(ctx, kind, value, now.Add(-24*time.Hour))
	if err != nil {
		return err
	}
	total := 0
	for _, f := range failures {
		total += f.Failed
	}
	for _, f := range failures {
		if total < limit {
			break
		}
		total -= f.Failed
		if total < limit {
			return domain.RetryAfter(domain.ErrRateLimited, f.CreatedAt.Add(24*time.Hour).Sub(now))
		}
	}
	return nil
}

// consumeOTP counts the guess atomically and closes a code at most once.
//
// It checks the newest code that reached the user: while a WhatsApp resend is
// still on its way, or after it failed, the previous code keeps working.
func (s *Service) consumeOTP(ctx context.Context, kind, value, purpose, channel, codeHash string, onVerified func(string, time.Time) error) error {
	record, err := s.repo.CurrentOTP(ctx, kind, value, channelWhatsAppPending)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrInvalidOTP
	}
	if err != nil {
		return err
	}
	if record.Purpose != purpose || (channel != "" && record.Channel != channel) {
		return domain.ErrInvalidOTP
	}
	if record.ConsumedAt != nil {
		return closedOTPError(record)
	}
	now := s.clock.Now()
	if !now.Before(record.ExpiresAt) {
		_ = s.repo.CloseOTP(ctx, record.ID, domain.OTPReasonExpired, now)
		return domain.ErrOTPExpired
	}
	if err := s.checkOTPFailures(ctx, kind, value, now); err != nil {
		return err
	}

	attempts, err := s.repo.RegisterOTPAttempt(ctx, record.ID, now)
	if errors.Is(err, domain.ErrNotFound) {
		// Closed or used up by a parallel request since it was read.
		if fresh, lookupErr := s.repo.OTPByID(ctx, record.ID); lookupErr == nil && fresh.ConsumedAt != nil {
			return closedOTPError(fresh)
		}
		return domain.ErrOTPAttemptsExceeded
	}
	if err != nil {
		return err
	}

	if !CompareCode(record.CodeHash, codeHash) {
		remaining := record.MaxAttempts - attempts
		if remaining <= 0 {
			_ = s.repo.CloseOTP(ctx, record.ID, domain.OTPReasonAttempts, now)
			return domain.ErrOTPAttemptsExceeded
		}
		return &domain.OTPAttemptError{Remaining: remaining}
	}
	if onVerified == nil {
		onVerified = func(id string, at time.Time) error {
			return s.repo.CloseOTP(ctx, id, domain.OTPReasonVerified, at)
		}
	}
	if err := onVerified(record.ID, now); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrOTPAlreadyUsed
		}
		return err
	}
	return nil
}

// closedOTPError — жабылған кодқа сәйкес қате.
func closedOTPError(record repository.OTPRecord) error {
	switch record.ConsumedReason {
	case domain.OTPReasonVerified:
		return domain.ErrOTPAlreadyUsed
	case domain.OTPReasonAttempts:
		return domain.ErrOTPAttemptsExceeded
	case domain.OTPReasonExpired:
		return domain.ErrOTPExpired
	default:
		// Replaced by a newer code, or never delivered: nothing valid to try.
		return domain.ErrInvalidOTP
	}
}
