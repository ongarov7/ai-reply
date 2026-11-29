package config

import (
	"strings"
	"testing"
)

func TestWhatsAppOTPRequiresGreenAPICredentials(t *testing.T) {
	setValidEnv(t)
	t.Setenv("AUTH_DEMO_MODE", "false")
	t.Setenv("OTP_CHANNEL", "whatsapp")
	t.Setenv("GREEN_API_URL", "")
	t.Setenv("GREEN_API_INSTANCE_ID", "")
	t.Setenv("GREEN_API_TOKEN", "")

	_, err := Load("")
	for _, field := range []string{"GREEN_API_URL", "GREEN_API_INSTANCE_ID", "GREEN_API_TOKEN"} {
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Fatalf("missing %s error for WhatsApp: %v", field, err)
		}
	}

	t.Setenv("GREEN_API_URL", "https://green-api.example")
	t.Setenv("GREEN_API_INSTANCE_ID", "123456")
	t.Setenv("GREEN_API_TOKEN", "test_token")
	if _, err := Load(""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GREEN_API_URL", "http://test.example")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "GREEN_API_URL") {
		t.Fatalf("non-HTTPS provider URL accepted: %v", err)
	}
}
