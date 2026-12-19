package workflow

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ekken/internal/features/workflow/node"
)

var testPNGBytes = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

func TestLogMedia_Base64ScreenshotAndDeleteCleanup(t *testing.T) {
	dataDir := t.TempDir()
	sse := NewWorkflowEventStream()
	svc := NewRuntimeService(nil, nil, sse, dataDir)

	b64 := base64.StdEncoding.EncodeToString(testPNGBytes)
	media := svc.CaptureLogMedia("wf-screen", b64, &node.NodeResponseType{
		Mime:     "image/png",
		Encoding: "base64",
	})
	if media == nil {
		t.Fatal("expected captured LogMedia for base64 screenshot")
	}
	if media.Kind != "image" || media.Mime != "image/png" {
		t.Fatalf("unexpected media metadata: %+v", media)
	}
	if !strings.HasPrefix(media.URL, "/api/workflows/wf-screen/media/") {
		t.Fatalf("unexpected media URL: %q", media.URL)
	}

	mediaID := filepath.Base(media.URL)
	resolvedPath, mimeType, err := svc.ResolveLogMedia("wf-screen", mediaID)
	if err != nil {
		t.Fatalf("ResolveLogMedia failed: %v", err)
	}
	if mimeType != "image/png" {
		t.Fatalf("mimeType = %q, want image/png", mimeType)
	}
	gotBytes, err := os.ReadFile(resolvedPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if !bytes.Equal(gotBytes, testPNGBytes) {
		t.Fatal("decoded media bytes mismatch")
	}

	// Ensure OnLogWithMedia persists Media in log entries.
	svc.OnLogWithMedia("wf-screen", "debug", "saved screenshot", "BASE64", media)
	logs := svc.Logs("wf-screen")
	if len(logs) != 1 || logs[0].Media == nil || logs[0].Media.URL != media.URL {
		t.Fatalf("expected LogEntry to retain Media, got %+v", logs)
	}

	// DeleteLogs must remove the cached media directory too.
	if err := svc.DeleteLogs("wf-screen"); err != nil {
		t.Fatalf("DeleteLogs failed: %v", err)
	}
	if _, err := os.Stat(svc.workflowMediaDir("wf-screen")); !os.IsNotExist(err) {
		t.Fatalf("expected workflow media dir to be deleted, stat err = %v", err)
	}
}

func TestLogMedia_JSONImageBase64AndLocalFileRef(t *testing.T) {
	dataDir := t.TempDir()
	sse := NewWorkflowEventStream()
	svc := NewRuntimeService(nil, nil, sse, dataDir)

	// 1. JSON map with image_base64
	b64 := base64.StdEncoding.EncodeToString(testPNGBytes)
	m1 := svc.CaptureLogMedia("wf-img", map[string]any{
		"mime_type":    "image/png",
		"image_base64": b64,
	}, &node.NodeResponseType{Mime: "application/json"})
	if m1 == nil || m1.Kind != "image" {
		t.Fatalf("expected image LogMedia from image_base64, got %+v", m1)
	}

	// 2. JSON map with local output_path (CSV)
	csvPath := filepath.Join(t.TempDir(), "report.csv")
	if err := os.WriteFile(csvPath, []byte("name,score\nalice,95\n"), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}
	m2 := svc.CaptureLogMedia("wf-img", map[string]any{
		"output_path": csvPath,
	}, &node.NodeResponseType{Mime: "application/json"})
	if m2 == nil || m2.Kind != "csv" || m2.Name != "report.csv" {
		t.Fatalf("expected csv LogMedia from output_path, got %+v", m2)
	}

	resolvedCSV, mimeCSV, err := svc.ResolveLogMedia("wf-img", filepath.Base(m2.URL))
	if err != nil {
		t.Fatalf("ResolveLogMedia csv failed: %v", err)
	}
	if resolvedCSV != csvPath {
		t.Fatalf("resolved path = %q, want %q", resolvedCSV, csvPath)
	}
	if !strings.HasPrefix(mimeCSV, "text/csv") {
		t.Fatalf("mime = %q, want text/csv*", mimeCSV)
	}

	// 3. Reject path traversal and raw .ref file access
	if _, _, err := svc.ResolveLogMedia("wf-img", "../secret.png"); err == nil {
		t.Fatal("expected traversal mediaID to fail")
	}
	if _, _, err := svc.ResolveLogMedia("../other", "abc.png"); err == nil {
		t.Fatal("expected traversal wfID to fail")
	}
	refID := strings.TrimSuffix(filepath.Base(m2.URL), ".csv") + ".ref"
	if _, _, err := svc.ResolveLogMedia("wf-img", refID); err == nil {
		t.Fatal("expected direct .ref access to be rejected")
	}
}
