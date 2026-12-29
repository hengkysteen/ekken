package whatsapp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/credential"
)

func TestWhatsAppConnectorCleanup(t *testing.T) {
	previousManager, previousRegistry := GlobalManager, credential.GlobalConnectorRegistry
	GlobalManager = &WhatsAppManager{qrCancels: make(map[string]context.CancelFunc)}
	registry := credential.NewConnectorRegistry()
	credential.GlobalConnectorRegistry = registry
	t.Cleanup(func() {
		GlobalManager = previousManager
		credential.GlobalConnectorRegistry = previousRegistry
	})

	dataDir := t.TempDir()
	database, err := db.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := (&Module{}).Init(database, config.Config{DataDir: dataDir}); err != nil {
		t.Fatal(err)
	}
	repository, err := credential.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	service := credential.New(repository)
	const sessionID = "test-session"
	sessionDir := filepath.Join(GlobalManager.dataDir, sessionID)

	for _, operation := range []string{"cancel", "delete"} {
		t.Run(operation, func(t *testing.T) {
			if err := os.Mkdir(sessionDir, 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			GlobalManager.qrCancels[sessionID] = cancel

			if operation == "cancel" {
				if err := registry.Cancel("whatsapp", sessionID); err != nil {
					t.Fatal(err)
				}
			} else {
				for _, provider := range []string{"other", "whatsapp"} {
					item, err := service.Create(credential.Credential{
						Name: provider, Key: provider, Value: sessionID, Type: "connector",
						Meta: map[string]any{"provider": provider, "session_id": sessionID},
					})
					if err != nil {
						t.Fatal(err)
					}
					if err := service.Delete(item.ID); err != nil {
						t.Fatal(err)
					}
					if provider == "other" {
						if _, err := os.Stat(sessionDir); err != nil {
							t.Fatalf("WhatsApp session after deleting another provider's credential: %v", err)
						}
					}
				}
			}

			if ctx.Err() != context.Canceled {
				t.Error("pairing was not canceled")
			}
			if _, err := os.Stat(sessionDir); !os.IsNotExist(err) {
				t.Fatalf("expected session directory to be removed, got %v", err)
			}
		})
	}
}
