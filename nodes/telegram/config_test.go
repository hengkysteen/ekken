package telegram

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadTelegramApp(t *testing.T) {
	oldID, oldHash := telegramAppID, telegramAppHash
	t.Cleanup(func() { telegramAppID, telegramAppHash = oldID, oldHash })
	t.Chdir(t.TempDir())
	t.Setenv("EKKEN_TELEGRAM_API_ID", "")
	t.Setenv("EKKEN_TELEGRAM_API_HASH", "")

	dir := filepath.Join("nodes", "telegram")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".telegram.mk"), []byte("# Local app\nTELEGRAM_API_ID = 12345 # ID\nTELEGRAM_API_HASH = local-hash\n"), 0600); err != nil {
		t.Fatal(err)
	}
	telegramAppID, telegramAppHash = "67890", "release-hash"
	if id, hash := loadTelegramApp("development"); id != 12345 || hash != "local-hash" {
		t.Fatal("development did not read the local Telegram app configuration")
	}
	t.Setenv("EKKEN_TELEGRAM_API_ID", "23456")
	if id, hash := loadTelegramApp("development"); id != 12345 || hash != "local-hash" {
		t.Fatal("partial development override changed the configured app")
	}
	t.Setenv("EKKEN_TELEGRAM_API_HASH", "override-hash")
	if id, hash := loadTelegramApp("development"); id != 23456 || hash != "override-hash" {
		t.Fatal("development did not use the explicit Telegram environment override")
	}
	if id, hash := loadTelegramApp("production"); id != 67890 || hash != "release-hash" {
		t.Fatal("production did not use the embedded Telegram app configuration")
	}
}
