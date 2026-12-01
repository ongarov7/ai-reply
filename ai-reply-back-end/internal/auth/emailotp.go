package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/email"
	"github.com/aireply/ai-reply-back-end/internal/logging"
	"github.com/aireply/ai-reply-back-end/internal/repository"
)

// emailSendTimeout — хатты жіберуге берілетін ең ұзақ уақыт (қайталаумен бірге).
const emailSendTimeout = 12 * time.Second

// Кодтың жеткізілу тәсілі (otp_codes.channel).
const (
	channelEmail  = "email"
	channelStub   = "stub"   // демо: AUTH_DEMO_OTP, хат жоқ
	channelReview = "review" // App Review / Play review: REVIEW_LOGIN_CODE, хат жоқ
	// channelNone — тіркелгісі жоқ поштаға жою коды: хат жоқ, кодты ешкім алмайды.
	channelNone = "none"
)

// EmailChallenge — кодты сұрау нәтижесі.
//
// It is the same for an address we know and one we have never seen, so the
// endpoint cannot be used to find out who has an account.
type EmailChallenge struct {
	MaskedEmail string
	ExpiresIn   int // секунд
	ResendAfter int // секунд
	CodeLength  int
	DemoMode    bool
}

// RequestEmailOTP — поштаға кіру коды. Тіркелу мен кіру — бір ағын.
func (s *Service) RequestEmailOTP(ctx context.Context, rawEmail, locale string) (EmailChallenge, error) {
	return s.requestEmailOTP(ctx, rawEmail, locale, domain.OTPPurposeLogin, false)
}

// VerifyEmailOTP — кодты тексереді, тіркелгіні табады не ашады және сессия береді.
func (s *Service) VerifyEmailOTP(ctx context.Context, rawEmail, code string, info DeviceInfo) (Session, error) {
	address, err := s.consumeEmailOTP(ctx, rawEmail, code, domain.OTPPurposeLogin)
	if err != nil {
		return Session{}, err
	}
	user, isNew, err := s.userForVerifiedEmail(ctx, address, info)
	if err != nil {
		return Session{}, err
	}
	return s.openSession(ctx, user, isNew, info)
}

// RequestLinkEmailOTP — поштасы жоқ тіркелгіге (мысалы, телефонмен ашылған) пошта қосу коды.
//
// Accounts opened with a phone number can add e-mail as a sign-in method
// by proving the address while signed in.
func (s *Service) RequestLinkEmailOTP(ctx context.Context, user domain.User, rawEmail, locale string) (EmailChallenge, error) {
	if user.Email != "" {
		return EmailChallenge{}, domain.ErrConflict
	}
	return s.requestEmailOTP(ctx, rawEmail, locale, domain.OTPPurposeLinkEmail, false)
}

// VerifyLinkEmailOTP — кодты тексеріп, поштаны осы тіркелгіге бекітеді.
func (s *Service) VerifyLinkEmailOTP(ctx context.Context, user domain.User, rawEmail, code string) (domain.User, error) {
	if user.Email != "" {
		return domain.User{}, domain.ErrConflict
	}
	address, err := s.consumeEmailOTP(ctx, rawEmail, code, domain.OTPPurposeLinkEmail)
	if err != nil {
		return domain.User{}, err
	}
	if err := s.repo.AttachEmail(ctx, user.ID, address, s.clock.Now()); err != nil {
		return domain.User{}, err
	}
	s.log.Info("email linked to account")
	return s.repo.UserByID(ctx, user.ID)
}

// requestEmailOTP — кодты шығарады. silent: хатсыз және ешкім білмейтін код.
//
// The silent mode serves account deletion for an address without an account:
// it runs the same cooldown, quotas, failure lock-out and attempt limit and
// stores a random four-digit code like any other, only never sent, so neither
// the confirm answers nor the sign-in cooldown tell whether the address has an
// account. A lucky guess reaches an account that does not exist and gets the
// same {"deleted": true} a real deletion gets.
func (s *Service) requestEmailOTP(ctx context.Context, rawEmail, locale, purpose string, silent bool) (EmailChallenge, error) {
	address, err := NormalizeEmail(rawEmail)
	if err != nil {
		return EmailChallenge{}, err
	}
	now := s.clock.Now()
	cooldown := s.cfg.OTPResendCooldown

	if err := s.checkOTPRequest(ctx, domain.IdentityEmail, address, now, cooldown); err != nil {
		return EmailChallenge{}, err
	}

	code, channel, err := s.emailCode(address, silent)
	if err != nil {
		return EmailChallenge{}, err
	}
	deliver := channel == channelEmail
	record, err := s.repo.IssueOTP(ctx, repository.OTPRecord{
		Kind:        domain.IdentityEmail,
		Value:       address,
		Purpose:     purpose,
		Channel:     channel,
		CodeHash:    hashOTP(s.emailOTPKey, domain.IdentityEmail, purpose, address, code),
		MaxAttempts: s.cfg.OTPMaxAttempts,
		ExpiresAt:   now.Add(s.cfg.OTPTTL),
	}, now, now.Add(-cooldown))
	if errors.Is(err, domain.ErrOTPCooldown) {
		// A parallel request for the same address issued a code first.
		return EmailChallenge{}, domain.RetryAfter(domain.ErrOTPCooldown, cooldown)
	}
	if err != nil {
		return EmailChallenge{}, err
	}

	if deliver {
		// Not cancelled with the request: a mail the provider took may still
		// arrive, and closing its code as failed would skip the cooldown.
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), emailSendTimeout)
		err := s.mail.SendOTP(sendCtx, email.OTPMessage{
			To: address, Code: code, Locale: locale, TTL: s.cfg.OTPTTL, Reference: record.ID, Purpose: purpose,
		})
		cancel()
		if err != nil {
			// The code never reached the user: close it, so it can neither be
			// used nor hold back an immediate retry.
			_ = s.repo.CloseOTP(context.WithoutCancel(ctx), record.ID, domain.OTPReasonDeliveryFailed, now)
			// Nobody can sign in by e-mail while this repeats: the operator hears about it.
			s.log.Warn("email otp delivery failed", "purpose", purpose, "error", err.Error(), logging.Alert())
			return EmailChallenge{}, domain.ErrEmailDelivery
		}
	}

	if channel == channelReview {
		// The address stays out of the log, as for every other code.
		s.log.Info("review login code issued", "purpose", purpose)
	} else {
		s.log.Info("email otp issued", "purpose", purpose, "channel", channel)
	}
	return EmailChallenge{
		MaskedEmail: maskEmail(address),
		ExpiresIn:   int(s.cfg.OTPTTL / time.Second),
		ResendAfter: int((cooldown + time.Second - 1) / time.Second),
		CodeLength:  otpDigits,
		DemoMode:    channel == channelStub,
	}, nil
}

// emailCode — жаңа код және оның жеткізілу тәсілі (silent — жоғарыдағы requestEmailOTP-ты қараңыз).
//
// The review address gets the configured review code without a mail, so App
// Review and Play review can sign in from the submission notes; every cap
// and attempt limit still applies to it. Without a mail provider only demo
// mode issues codes: the fixed demo code.
func (s *Service) emailCode(address string, silent bool) (code, channel string, err error) {
	if silent {
		// Fails exactly when a real code would: no provider and no demo mode.
		if s.mail == nil && !s.cfg.DemoMode && !(s.cfg.ReviewLogin() && address == s.cfg.ReviewEmail) {
			return "", "", domain.ErrEmailDelivery
		}
		code, err := NewOTPCode(s.random)
		return code, channelNone, err
	}
	if s.cfg.ReviewLogin() && address == s.cfg.ReviewEmail {
		return s.cfg.ReviewCode, channelReview, nil
	}
	if s.mail != nil {
		code, err := NewOTPCode(s.random)
		return code, channelEmail, err
	}
	if s.cfg.DemoMode {
		return s.cfg.DemoOTP, channelStub, nil
	}
	return "", "", domain.ErrEmailDelivery
}

// consumeEmailOTP — кодты тексеріп жабады; сәтті болса нормаланған поштаны қайтарады.
//
// Every guess is counted before it is compared, in one atomic statement, so
// parallel requests cannot exceed the attempt limit, and the final close is
// conditional, so one code opens at most one session.
func (s *Service) consumeEmailOTP(ctx context.Context, rawEmail, code, purpose string) (string, error) {
	address, err := NormalizeEmail(rawEmail)
	if err != nil {
		return "", err
	}
	code = strings.TrimSpace(code)
	if !isOTPCode(code) {
		return "", domain.ErrInvalidOTP
	}

	if err := s.consumeOTP(ctx, domain.IdentityEmail, address, purpose, "",
		hashOTP(s.emailOTPKey, domain.IdentityEmail, purpose, address, code), nil); err != nil {
		return "", err
	}
	return address, nil
}

// accountHoldingEmail — поштаны иеленген тіркелгі: алдымен кіру тәсілі, содан кейін users.email.
//
// users.email alone covers accounts from before e-mail identities existed and
// accounts opened by a provider that was not authoritative for the address:
// whoever proves the mailbox reaches them, exactly as with e-mail recovery.
func (s *Service) accountHoldingEmail(ctx context.Context, address string) (domain.User, error) {
	user, err := s.repo.UserByAuthIdentity(ctx, domain.IdentityEmail, address)
	if errors.Is(err, domain.ErrNotFound) {
		user, err = s.repo.UserByIdentity(ctx, domain.IdentityEmail, address)
	}
	return user, err
}

// userForVerifiedEmail — дәлелденген пошта бойынша тіркелгі: бар болса сол, жоқ болса жаңасы.
func (s *Service) userForVerifiedEmail(ctx context.Context, address string, info DeviceInfo) (domain.User, bool, error) {
	now := s.clock.Now()
	user, err := s.accountHoldingEmail(ctx, address)
	switch {
	case err == nil:
		if err := s.repo.ConfirmEmail(ctx, user.ID, address, now); err != nil {
			return domain.User{}, false, err
		}
		s.touchUser(ctx, user, info)
		return user, false, nil
	case !errors.Is(err, domain.ErrNotFound):
		return domain.User{}, false, err
	}

	created, err := s.repo.CreateUserWithIdentities(ctx, s.newUser(info, address), &now, domain.Identity{
		Kind: domain.IdentityEmail, Value: address, ProviderEmail: address,
		ProviderEmailVerified: true, VerifiedAt: &now,
	})
	if errors.Is(err, domain.ErrConflict) {
		// A parallel request created the account a moment ago.
		user, err := s.repo.UserByIdentity(ctx, domain.IdentityEmail, address)
		return user, false, err
	}
	if err != nil {
		return domain.User{}, false, err
	}
	if err := s.provision(ctx, created, info); err != nil {
		return domain.User{}, false, err
	}
	return created, true, nil
}
