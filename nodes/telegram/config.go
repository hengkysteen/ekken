package telegram

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Supplied by the release build for Telegram account pairing.
var telegramAppID, telegramAppHash string

func loadTelegramApp(mode string) (int, string) {
	if mode == "development" {
		if id, hash := parseTelegramApp(os.Getenv("EKKEN_TELEGRAM_API_ID"), os.Getenv("EKKEN_TELEGRAM_API_HASH")); id != 0 {
			return id, hash
		}
		if id, hash := loadLocalTelegramApp(); id != 0 {
			return id, hash
		}
	}
	return parseTelegramApp(telegramAppID, telegramAppHash)
}

func loadLocalTelegramApp() (int, string) {
	data, err := os.ReadFile(filepath.Join("nodes", "telegram", ".telegram.mk"))
	if err != nil {
		return 0, ""
	}
	var rawID, rawHash string
	for line := range strings.SplitSeq(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "TELEGRAM_API_ID":
			rawID = value
		case "TELEGRAM_API_HASH":
			rawHash = value
		}
	}
	return parseTelegramApp(rawID, rawHash)
}

func parseTelegramApp(rawID, hash string) (int, string) {
	id, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 32)
	hash = strings.TrimSpace(hash)
	if err != nil || id <= 0 || hash == "" {
		return 0, ""
	}
	return int(id), hash
}
