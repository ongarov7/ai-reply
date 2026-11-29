package config

import (
	"strings"
	"testing"
	"time"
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

func TestWhatsAppResendCooldownIsSeparateFromEmail(t *testing.T) {
	setValidEnv(t)
	t.Setenv("OTP_RESEND_COOLDOWN", "")
	t.Setenv("WHATSAPP_OTP_RESEND_COOLDOWN", "")
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{
		{"", time.Minute},
		{"0", time.Minute}, // never "no wait"
		{"-5s", time.Minute},
		{"90s", 90 * time.Second},
	} {
		t.Setenv("WHATSAPP_OTP_RESEND_COOLDOWN", tc.value)
		cfg, err := Load("")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.WhatsAppResendCooldown != tc.want || cfg.Auth.OTPResendCooldown != 32*time.Second {
			t.Fatalf("%q: WhatsApp %s, e-mail %s", tc.value, cfg.Auth.WhatsAppResendCooldown, cfg.Auth.OTPResendCooldown)
		}
	}
}
