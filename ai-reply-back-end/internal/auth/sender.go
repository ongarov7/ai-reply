package auth

import (
	"context"
	"errors"
	"log/slog"

	"github.com/aireply/ai-reply-back-end/config"
)

// Destination — кодты қайда жіберу керек.
type Destination struct {
	Kind    string // phone | email
	Value   string // E.164 немесе email
	Country string
	Locale  string
}

// Sender — OTP жеткізу арнасы.
type Sender interface {
	Channel() string
	Send(ctx context.Context, dst Destination, code string) error
}

// ErrSenderUnavailable — нақты провайдер әлі қосылмаған.
var ErrSenderUnavailable = errors.New("auth: otp sender is not configured")

// StubSender — демо режимі: ештеңе жібермейді, кодты ешқашан жазбайды.
type StubSender struct{ Log *slog.Logger }

// Channel — арна аты.
func (StubSender) Channel() string { return "stub" }

// Send — жеткізу жоқ; тек оқиға белгіленеді (кодсыз).
func (s StubSender) Send(_ context.Context, dst Destination, _ string) error {
	if s.Log != nil {
		s.Log.Info("otp issued", "channel", "stub", "kind", dst.Kind, "country", dst.Country)
	}
	return nil
}

// UnavailableSender — арна таңдалған, бірақ адаптер жоқ. Жалған «сәтті» жауап бермейді.
type UnavailableSender struct{ Name string }

// Channel — арна аты.
func (u UnavailableSender) Channel() string { return u.Name }

// Send — әрқашан қате: жеткізілмеген хабарды жеткізілді деп көрсетпейміз.
func (u UnavailableSender) Send(context.Context, Destination, string) error {
	return ErrSenderUnavailable
}

// NewSender — арна атауы бойынша жеткізушіні таңдайды.
func NewSender(cfg config.Auth, log *slog.Logger) Sender {
	switch cfg.OTPChannel {
	case "", channelStub:
		return StubSender{Log: log}
	case channelWhatsApp:
		return newWhatsAppSender(cfg.GreenAPI)
	default:
		return UnavailableSender{Name: cfg.OTPChannel}
	}
}
