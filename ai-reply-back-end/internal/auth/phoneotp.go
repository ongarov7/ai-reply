package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/logging"
	"github.com/aireply/ai-reply-back-end/internal/repository"
)

func (s *Service) requestPhoneOTP(ctx context.Context, identity Identity, locale, purpose string) (Challenge, error) {
	if !s.cfg.DemoMode && !s.WhatsAppEnabled() {
		return Challenge{}, domain.ErrAuthProviderUnavailable
	}
	now := s.clock.Now()
	// Per number across every device and IP; e-mail keeps OTP_RESEND_COOLDOWN.
	cooldown := s.cfg.WhatsAppResendCooldown
	// A queued code replaces the open ones only once it has been delivered.
	issue := s.repo.QueueOTP
	if s.cfg.DemoMode {
		// The local demo has no external delivery to wait for.
		cooldown = 0
		issue = s.repo.IssueOTP
	}
	if err := s.checkOTPRequest(ctx, identity.Kind, identity.Value, now, cooldown); err != nil {
		return Challenge{}, err
	}

	code := s.cfg.DemoOTP
	channel := channelStub
	if !s.cfg.DemoMode {
		var err error
		code, err = NewOTPCode(s.random)
		if err != nil {
			return Challenge{}, err
		}
		channel = channelWhatsAppPending
	}

	record, err := issue(ctx, repository.OTPRecord{
		Kind:        identity.Kind,
		Value:       identity.Value,
		Purpose:     purpose,
		Channel:     channel,
		CodeHash:    s.hashPhoneOTP(identity, purpose, code),
		MaxAttempts: s.cfg.OTPMaxAttempts,
		ExpiresAt:   now.Add(s.cfg.OTPTTL),
	}, now, now.Add(-cooldown))
	if errors.Is(err, domain.ErrOTPCooldown) {
		return Challenge{}, domain.RetryAfter(domain.ErrOTPCooldown, cooldown)
	}
	if err != nil {
		return Challenge{}, err
	}

	if !s.cfg.DemoMode {
		dst := Destination{Kind: identity.Kind, Value: identity.Value, Country: identity.Country, Locale: locale}
		if err := s.deliverPhoneOTP(ctx, record.ID, dst, code); err != nil {
			return Challenge{}, err
		}
		channel = channelWhatsApp
	}

	s.log.Info("phone otp issued", "country", identity.Country, "channel", channel)
	return Challenge{
		Kind:        identity.Kind,
		Masked:      identity.Masked,
		Channel:     channel,
		ExpiresIn:   int(record.ExpiresAt.Sub(s.clock.Now()) / time.Second),
		ResendAfter: int((cooldown + time.Second - 1) / time.Second),
		DemoMode:    s.cfg.DemoMode,
	}, nil
}

// whatsAppSendTimeout bounds one GREEN-API call; the HTTP client gives up sooner.
const whatsAppSendTimeout = 15 * time.Second

func (s *Service) deliverPhoneOTP(ctx context.Context, id string, dst Destination, code string) error {
	// The send and its bookkeeping finish even if the app disconnects: an
	// aborted call may still reach WhatsApp, and recording it as failed would
	// let the next request send another message without the cooldown.
	detached := context.WithoutCancel(ctx)
	sendCtx, cancelSend := context.WithTimeout(detached, whatsAppSendTimeout)
	sendErr := s.send.Send(sendCtx, dst, code)
	cancelSend()
	resultCtx, cancel := context.WithTimeout(detached, 5*time.Second)
	defer cancel()
	now := s.clock.Now()
	if sendErr != nil {
		if err := s.repo.CloseOTP(resultCtx, id, domain.OTPReasonDeliveryFailed, now); err != nil && !errors.Is(err, domain.ErrNotFound) {
			s.log.Warn("could not close failed WhatsApp OTP", "error", err.Error())
		}
		// Nobody can sign in with WhatsApp while this repeats (an unlinked
		// instance, say): the operator hears about it. The error never holds the token.
		s.log.Warn("WhatsApp OTP delivery failed", "error", sendErr.Error(), logging.Alert())
		return domain.ErrAuthProviderUnavailable
	}
	if err := s.repo.MarkOTPDelivered(resultCtx, id, channelWhatsAppPending, channelWhatsApp, now); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrAuthProviderUnavailable
		}
		return err
	}
	return nil
}

func (s *Service) verifyPhoneOTP(ctx context.Context, identity Identity, code string, info DeviceInfo) (Session, error) {
	if err := s.consumePhoneOTP(ctx, identity, code, domain.OTPPurposeLogin, nil); err != nil {
		return Session{}, err
	}
	user, isNew, err := s.findOrCreatePhoneUser(ctx, identity, info)
	if err != nil {
		return Session{}, err
	}
	return s.openSession(ctx, user, isNew, info)
}

func (s *Service) consumePhoneOTP(ctx context.Context, identity Identity, code, purpose string, onVerified func(string, time.Time) error) error {
	channel := channelWhatsApp
	switch {
	case s.cfg.DemoMode:
		channel = channelStub
	case !s.WhatsAppEnabled():
		return domain.ErrInvalidOTP
	}
	code = strings.TrimSpace(code)
	if !isOTPCode(code) {
		return domain.ErrInvalidOTP
	}
	return s.consumeOTP(ctx, identity.Kind, identity.Value, purpose, channel,
		s.hashPhoneOTP(identity, purpose, code), onVerified)
}

func (s *Service) hashPhoneOTP(identity Identity, purpose, code string) string {
	if s.cfg.DemoMode && purpose == domain.OTPPurposeLogin {
		// Preserve locally issued demo codes across updates without accepting them in production.
		return HashCode(s.cfg.AccessSecret, identity.Kind, identity.Value, code)
	}
	return hashOTP(s.phoneOTPKey, identity.Kind, purpose, identity.Value, code)
}

// RequestLinkPhoneOTP sends a WhatsApp code usable only on this account.
func (s *Service) RequestLinkPhoneOTP(ctx context.Context, user domain.User, rawPhone, locale string) (Challenge, error) {
	identity, err := linkPhoneIdentity(user, rawPhone)
	if err != nil {
		return Challenge{}, err
	}
	return s.requestPhoneOTP(ctx, identity, locale, domain.OTPPurposeLinkPhone+":"+user.ID)
}

// VerifyLinkPhoneOTP adds an unclaimed phone after proof of ownership.
func (s *Service) VerifyLinkPhoneOTP(ctx context.Context, user domain.User, rawPhone, code string) (domain.User, error) {
	identity, err := linkPhoneIdentity(user, rawPhone)
	if err != nil {
		return domain.User{}, err
	}
	err = s.consumePhoneOTP(ctx, identity, code, domain.OTPPurposeLinkPhone+":"+user.ID, func(otpID string, at time.Time) error {
		return s.repo.VerifyPhoneLink(ctx, otpID, user.ID, identity.Value, identity.Country, at)
	})
	if err != nil {
		return domain.User{}, err
	}
	return s.repo.UserByID(ctx, user.ID)
}

func linkPhoneIdentity(user domain.User, rawPhone string) (Identity, error) {
	identity, err := ParseIdentity(rawPhone)
	if err != nil || identity.Kind != domain.IdentityPhone {
		return Identity{}, domain.InvalidField("phone", "invalid phone number")
	}
	if user.Phone != "" && user.Phone != identity.Value {
		return Identity{}, domain.ConflictField("phone", "account already has a phone number")
	}
	return identity, nil
}

func (s *Service) findOrCreatePhoneUser(ctx context.Context, identity Identity, info DeviceInfo) (domain.User, bool, error) {
	// Existing phone accounts keyed their sign-in by users.phone. This also
	// covers older records where the separate identity write never committed.
	user, err := s.repo.UserByIdentity(ctx, identity.Kind, identity.Value)
	switch {
	case err == nil:
		if user.Status != domain.UserActive {
			return domain.User{}, false, domain.ErrAccountDisabled
		}
		verified, err := s.repo.HasVerifiedPhone(ctx, user.ID, identity.Value)
		if err != nil {
			return domain.User{}, false, err
		}
		if !verified {
			if err := s.repo.AttachPhone(ctx, user.ID, identity.Value, identity.Country, s.clock.Now()); err != nil {
				return domain.User{}, false, err
			}
		}
		s.touchUser(ctx, user, info)
		return user, false, nil
	case !errors.Is(err, domain.ErrNotFound):
		return domain.User{}, false, err
	}

	fresh := s.newUser(info, "")
	fresh.Phone = identity.Value
	now := s.clock.Now()
	created, err := s.repo.CreateUserWithIdentities(ctx, fresh, nil, domain.Identity{
		Kind: identity.Kind, Value: identity.Value, Country: identity.Country, VerifiedAt: &now,
	})
	if errors.Is(err, domain.ErrConflict) {
		user, err := s.repo.UserByIdentity(ctx, identity.Kind, identity.Value)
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
