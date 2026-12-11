package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

const (
	channelWhatsApp        = "whatsapp"
	channelWhatsAppPending = "whatsapp-pending"
)

type whatsAppSender struct {
	endpoint string
	client   *http.Client
}

func newWhatsAppSender(cfg config.GreenAPI) *whatsAppSender {
	return &whatsAppSender{
		endpoint: strings.TrimRight(cfg.URL, "/") + "/waInstance" + cfg.InstanceID + "/sendMessage/" + cfg.Token,
		client: &http.Client{
			Timeout: 10 * time.Second,
			// The provider puts the token in the URL path. Keep it on the configured origin.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (*whatsAppSender) Channel() string { return channelWhatsApp }

func (s *whatsAppSender) Send(ctx context.Context, dst Destination, code string) error {
	if dst.Kind != domain.IdentityPhone || !strings.HasPrefix(dst.Value, "+") || !isOTPCode(code) {
		return errors.New("invalid WhatsApp OTP destination or code")
	}
	payload, err := json.Marshal(struct {
		ChatID  string `json:"chatId"`
		Message string `json:"message"`
	}{
		ChatID:  strings.TrimPrefix(dst.Value, "+") + "@c.us",
		Message: whatsAppOTPMessage(code, dst.Locale),
	})
	if err != nil {
		return errors.New("could not encode WhatsApp OTP request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("could not build GREEN-API request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		// HTTP client errors can contain the request URL, including the provider token.
		return errors.New("GREEN-API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("GREEN-API returned HTTP %d", resp.StatusCode)
	}
	var ack struct {
		ID string `json:"idMessage"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&ack); err != nil || strings.TrimSpace(ack.ID) == "" {
		return errors.New("GREEN-API did not acknowledge the message")
	}
	return nil
}

func whatsAppOTPMessage(code, locale string) string {
	switch domain.NormalizeLocale(strings.ToLower(strings.TrimSpace(locale))) {
	case "kk":
		return "Reply AI қолданбасына кіру коды: " + code + ". Кодты ешкімге бермеңіз."
	case "ru":
		return "Код для входа в Reply AI: " + code + ". Никому не сообщайте этот код."
	case "uz":
		return "Reply AI ilovasiga kirish kodi: " + code + ". Kodni hech kimga bermang."
	default:
		return "Your Reply AI sign-in code is " + code + ". Do not share this code."
	}
}
