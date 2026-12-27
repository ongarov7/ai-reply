package backup

import (
	"strings"
	"testing"
)

func TestFromEnv(t *testing.T) {
	token := "123456:" + strings.Repeat("a", 32)
	t.Setenv("SQLITE_PATH", "data/aireply.db")
	t.Setenv("TELEGRAM_BOT_TOKEN", token)
	t.Setenv("TELEGRAM_CHAT_ID", "")
	for _, id := range []string{"-123456", "-1002222222222", "-4503599627370495"} {
		t.Setenv("TELEGRAM_BACKUP_CHAT_ID", id)
		cfg, err := FromEnv()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Source != "data/aireply.db" || cfg.BotToken != token || cfg.ChatID != id {
			t.Fatal("incorrect backup configuration")
		}
	}
}

func TestFromEnvValidation(t *testing.T) {
	t.Setenv("SQLITE_PATH", "data/aireply.db")
	t.Setenv("TELEGRAM_CHAT_ID", "-1001111111111")
	t.Setenv("TELEGRAM_BOT_TOKEN", "123456:"+strings.Repeat("a", 32))
	t.Setenv("TELEGRAM_BACKUP_CHAT_ID", "-1002222222222")
	for _, tc := range []struct{ name, key, value string }{
		{"missing token", "TELEGRAM_BOT_TOKEN", ""},
		{"malformed token", "TELEGRAM_BOT_TOKEN", "invalid-secret"},
		{"placeholder token", "TELEGRAM_BOT_TOKEN", "123456:CHANGE_ME" + strings.Repeat("a", 32)},
		{"lowercase placeholder", "TELEGRAM_BOT_TOKEN", "123456:replace" + strings.Repeat("a", 32)},
		{"missing destination", "TELEGRAM_BACKUP_CHAT_ID", ""},
		{"public username", "TELEGRAM_BACKUP_CHAT_ID", "@public_channel"},
		{"invitation link", "TELEGRAM_BACKUP_CHAT_ID", "https://t.me/+example"},
		{"direct message", "TELEGRAM_BACKUP_CHAT_ID", "1002222222222"},
		{"zero", "TELEGRAM_BACKUP_CHAT_ID", "0"},
		{"negative zero", "TELEGRAM_BACKUP_CHAT_ID", "-0"},
		{"leading zeroes", "TELEGRAM_BACKUP_CHAT_ID", "-00123456"},
		{"non-numeric", "TELEGRAM_BACKUP_CHAT_ID", "-100xyz"},
		{"above 52 significant bits", "TELEGRAM_BACKUP_CHAT_ID", "-4503599627370496"},
		{"overflow", "TELEGRAM_BACKUP_CHAT_ID", "-1002222222222222222222"},
		{"alert destination", "TELEGRAM_BACKUP_CHAT_ID", "-1001111111111"},
		{"missing database", "SQLITE_PATH", ""},
		{"memory database", "SQLITE_PATH", ":memory:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			cfg, err := FromEnv()
			if cfg != (Config{}) || err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected a configuration error for %s", tc.key)
			}
			if tc.value != "" && strings.Contains(err.Error(), tc.value) {
				t.Fatalf("configuration error disclosed the value of %s", tc.key)
			}
		})
	}
}
