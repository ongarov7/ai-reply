package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aireply/ai-reply-back-end/config"
)

func TestWhatsAppSenderUsesGreenAPIQueue(t *testing.T) {
	const providerToken = "test_instance_token"
	stub := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/waInstance123456/sendMessage/"+providerToken ||
			r.Header.Get("Content-Type") != "application/json" {
			t.Error("unexpected GREEN-API HTTP request")
		}
		var message map[string]string
		if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
			t.Error(err)
		}
		if message["chatId"] != "77011234567@c.us" || !strings.Contains(message["message"], "Код для входа в AI Reply: 0042") {
			t.Errorf("unexpected WhatsApp message: %+v", message)
		}
		_, _ = w.Write([]byte(`{"idMessage":"provider-message-id"}`))
	}))
	defer stub.Close()
	sender := newWhatsAppSender(config.GreenAPI{URL: stub.URL + "/", InstanceID: "123456", Token: providerToken})
	sender.client.Transport = stub.Client().Transport

	if err := sender.Send(context.Background(), Destination{Kind: "phone", Value: "+77011234567", Locale: "ru-KZ"}, "0042"); err != nil {
		t.Fatal(err)
	}
}

type whatsAppRoundTripper func(*http.Request) (*http.Response, error)

func (f whatsAppRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestWhatsAppSenderKeepsURLTokenOutOfErrors(t *testing.T) {
	const secret = "test_secret"
	sender := newWhatsAppSender(config.GreenAPI{URL: "https://test.example", InstanceID: "123456", Token: secret})
	sender.client.Transport = whatsAppRoundTripper(func(r *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: r.Method, URL: r.URL.String(), Err: errors.New("transport error")}
	})
	err := sender.Send(context.Background(), Destination{Kind: "phone", Value: "+77011234567"}, "0042")
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("expected a redacted provider error, got %v", err)
	}
}
