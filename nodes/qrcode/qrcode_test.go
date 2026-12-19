package qrcodenode

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ekken/internal/features/workflow/node"
)

func newTestCtx() *node.NodeContext {
	ctx := context.Background()
	return &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
	}
}

func TestQRCodeGenerateAndDecode(t *testing.T) {
	dir := t.TempDir()

	// 1. Text / URL roundtrip
	urlQR := filepath.Join(dir, "url.png")
	genRes, err := (&QRCodeNode{Action: node.ActionFromMap(map[string]any{
		"type":        "generate",
		"mode":        "text",
		"content":     "https://ekken.dev/invoice/INV-2026-001",
		"size":        256,
		"output_path": urlQR,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("generate url qr failed: %v", err)
	}
	gm := genRes.Response.(map[string]any)
	if gm["output_path"] != urlQR || gm["mime_type"] != "image/png" {
		t.Fatalf("unexpected generate response: %+v", gm)
	}

	decRes, err := (&QRCodeNode{Action: node.ActionFromMap(map[string]any{
		"type":      "decode",
		"file_path": urlQR,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("decode url qr failed: %v", err)
	}
	if decRes.Response.(map[string]any)["text"] != "https://ekken.dev/invoice/INV-2026-001" {
		t.Fatalf("unexpected decoded text: %+v", decRes.Response)
	}

	// 2. Wi-Fi QR roundtrip
	wifiQR := filepath.Join(dir, "wifi.png")
	_, err = (&QRCodeNode{Action: node.ActionFromMap(map[string]any{
		"type":            "generate",
		"mode":            "wifi",
		"wifi_ssid":       "EkkenGuest",
		"wifi_password":   "secret123",
		"wifi_encryption": "WPA",
		"output_path":     wifiQR,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("generate wifi qr failed: %v", err)
	}
	decWifi, err := (&QRCodeNode{Action: node.ActionFromMap(map[string]any{
		"type":      "decode",
		"file_path": wifiQR,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("decode wifi qr failed: %v", err)
	}
	if decWifi.Response.(map[string]any)["text"] != "WIFI:T:WPA;S:EkkenGuest;P:secret123;;" {
		t.Fatalf("unexpected decoded wifi: %+v", decWifi.Response)
	}

	// 3. vCard QR roundtrip
	vcardQR := filepath.Join(dir, "vcard.png")
	_, err = (&QRCodeNode{Action: node.ActionFromMap(map[string]any{
		"type":        "generate",
		"mode":        "vcard",
		"vcard_name":  "Budi Santoso",
		"vcard_phone": "+628123456789",
		"vcard_email": "budi@example.com",
		"vcard_org":   "PT Nusantara",
		"output_path": vcardQR,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("generate vcard qr failed: %v", err)
	}
	decVcard, err := (&QRCodeNode{Action: node.ActionFromMap(map[string]any{
		"type":      "decode",
		"file_path": vcardQR,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("decode vcard qr failed: %v", err)
	}
	vText, _ := decVcard.Response.(map[string]any)["text"].(string)
	if !strings.Contains(vText, "BEGIN:VCARD") || !strings.Contains(vText, "FN:Budi Santoso") {
		t.Fatalf("unexpected decoded vcard: %q", vText)
	}
}

func TestQRCodeStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := &QRCodeNode{Action: node.ActionFromMap(map[string]any{"type": "generate"})}
	if _, err := n.Execute(&node.NodeContext{Stop: ctx.Done(), Context: ctx}); err != node.ErrNodeStopped {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}
}
