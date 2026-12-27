package backup

import (
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type Config struct {
	Source   string
	BotToken string
	ChatID   string
}

var telegramTokenPattern = regexp.MustCompile(`^\d{6,}:[A-Za-z0-9_-]{30,}$`)

// FromEnv never uses the alert chat as a fallback for database backups.
func FromEnv() (Config, error) {
	cfg := Config{
		Source:   strings.TrimSpace(os.Getenv("SQLITE_PATH")),
		BotToken: strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		ChatID:   strings.TrimSpace(os.Getenv("TELEGRAM_BACKUP_CHAT_ID")),
	}
	if cfg.Source == "" || cfg.Source == ":memory:" {
		return Config{}, errors.New("SQLITE_PATH must point to a database file")
	}
	upper := strings.ToUpper(cfg.BotToken)
	if !telegramTokenPattern.MatchString(cfg.BotToken) || strings.Contains(upper, "REPLACE") || strings.Contains(upper, "CHANGE_ME") {
		return Config{}, errors.New("TELEGRAM_BOT_TOKEN must be a valid bot token")
	}
	backupID, err := strconv.ParseInt(cfg.ChatID, 10, 64)
	if err != nil || backupID >= 0 || backupID <= -(1<<52) || strconv.FormatInt(backupID, 10) != cfg.ChatID {
		return Config{}, errors.New("TELEGRAM_BACKUP_CHAT_ID must be the negative numeric ID of a dedicated private group or channel")
	}
	alertChat := strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID"))
	if alertID, err := strconv.ParseInt(alertChat, 10, 64); err == nil && backupID == alertID {
		return Config{}, errors.New("TELEGRAM_BACKUP_CHAT_ID must differ from TELEGRAM_CHAT_ID")
	}
	return cfg, nil
}
