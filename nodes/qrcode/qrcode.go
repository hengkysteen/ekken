package qrcodenode

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"

	"github.com/liyue201/goqr"
	skip2qr "github.com/skip2/go-qrcode"
	_ "golang.org/x/image/webp"
)

type QRCodeNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "qrcode",
				Label:       "QR Code",
				Icon:        "https://api.iconify.design/mdi/qrcode.svg",
				Tags:        []string{"System", "Media"},
				Description: "Generate QR code PNG images (text, URL, Wi-Fi, vCard) or decode QR codes from local images.",
			},
			DefaultAction: "generate",
			Actions: []node.Action{
				{
					Type:         "generate",
					Label:        "Generate QR Code",
					Description:  "Generate a PNG QR code from text, URL, Wi-Fi config, or vCard",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "mode", Type: "string", Default: "text", Label: "Content Type", Options: []map[string]string{
							{"label": "Text / URL", "value": "text"},
							{"label": "Wi-Fi Network", "value": "wifi"},
							{"label": "Contact (vCard)", "value": "vcard"},
						}},
						{Key: "content", Type: "string", Default: "", Label: "Text or URL"},
						{Key: "wifi_ssid", Type: "string", Default: "", Label: "Wi-Fi SSID"},
						{Key: "wifi_password", Type: "string", Default: "", Label: "Wi-Fi Password"},
						{Key: "wifi_encryption", Type: "string", Default: "WPA", Label: "Encryption", Options: []map[string]string{
							{"label": "WPA / WPA2", "value": "WPA"},
							{"label": "WEP", "value": "WEP"},
							{"label": "Open (None)", "value": "nopass"},
						}},
						{Key: "vcard_name", Type: "string", Default: "", Label: "Full Name"},
						{Key: "vcard_phone", Type: "string", Default: "", Label: "Phone"},
						{Key: "vcard_email", Type: "string", Default: "", Label: "Email"},
						{Key: "vcard_org", Type: "string", Default: "", Label: "Organization"},
						{Key: "size", Type: "number", Default: 256, Label: "Size (px)"},
						{Key: "recovery_level", Type: "string", Default: "medium", Label: "Error Correction", Options: []map[string]string{
							{"label": "Low (7%)", "value": "low"},
							{"label": "Medium (15%)", "value": "medium"},
							{"label": "High (25%)", "value": "high"},
							{"label": "Highest (30%)", "value": "highest"},
						}},
						{Key: "output_path", Type: "string", Required: true, Label: "Output PNG Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "mode", Component: "select", Flex: 24},
						},
						{
							{Key: "content", Component: "textarea", Flex: 24, Options: map[string]any{
								"rows":        3,
								"placeholder": "https://example.com or any text",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"text"}},
							}},
						},
						{
							{Key: "wifi_ssid", Component: "input", Flex: 10, Options: map[string]any{
								"placeholder": "Office-WiFi",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"wifi"}},
							}},
							{Key: "wifi_password", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "password123",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"wifi"}},
							}},
							{Key: "wifi_encryption", Component: "select", Flex: 6, Options: map[string]any{
								"visible_if": map[string]any{"field": "mode", "values": []string{"wifi"}},
							}},
						},
						{
							{Key: "vcard_name", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": "Budi Santoso",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"vcard"}},
							}},
							{Key: "vcard_org", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": "PT Nusantara",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"vcard"}},
							}},
						},
						{
							{Key: "vcard_phone", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": "+628123456789",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"vcard"}},
							}},
							{Key: "vcard_email", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": "budi@example.com",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"vcard"}},
							}},
						},
						{
							{Key: "size", Component: "number", Flex: 12, Options: map[string]any{"min": 64, "max": 2048, "step": 32}},
							{Key: "recovery_level", Component: "select", Flex: 12},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/qrcode.png",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "qrcode.png",
							}},
						},
					},
				},
				{
					Type:         "decode",
					Label:        "Decode QR Code",
					Description:  "Scan and decode QR code content from a local image file",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/qrcode.png",
								"native_file_picker": true,
							}},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &QRCodeNode{Action: action}
		},
	})
}

func (n *QRCodeNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	switch n.Action.Type {
	case "generate":
		return n.executeGenerate(ctx)
	case "decode":
		return n.executeDecode(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown qrcode action: %s", n.Action.Type)
	}
}

func (n *QRCodeNode) executeGenerate(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	mode := strings.ToLower(getStringField(n.Action, "mode", ctx.Variables))
	if mode == "" {
		mode = "text"
	}

	var payload string
	switch mode {
	case "text":
		payload = getStringField(n.Action, "content", ctx.Variables)
		if payload == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("content is required")
		}
	case "wifi":
		ssid := getStringField(n.Action, "wifi_ssid", ctx.Variables)
		if ssid == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("wifi_ssid is required for wifi mode")
		}
		pass := getStringField(n.Action, "wifi_password", ctx.Variables)
		enc := getStringField(n.Action, "wifi_encryption", ctx.Variables)
		if enc == "" {
			enc = "WPA"
		}
		payload = fmt.Sprintf("WIFI:T:%s;S:%s;P:%s;;", enc, escapeWifi(ssid), escapeWifi(pass))
	case "vcard":
		name := getStringField(n.Action, "vcard_name", ctx.Variables)
		if name == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("vcard_name is required for vcard mode")
		}
		phone := getStringField(n.Action, "vcard_phone", ctx.Variables)
		email := getStringField(n.Action, "vcard_email", ctx.Variables)
		org := getStringField(n.Action, "vcard_org", ctx.Variables)

		var lines []string
		lines = append(lines, "BEGIN:VCARD", "VERSION:3.0", "FN:"+name)
		if org != "" {
			lines = append(lines, "ORG:"+org)
		}
		if phone != "" {
			lines = append(lines, "TEL:"+phone)
		}
		if email != "" {
			lines = append(lines, "EMAIL:"+email)
		}
		lines = append(lines, "END:VCARD")
		payload = strings.Join(lines, "\n")
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown mode '%s' (expected text, wifi, or vcard)", mode)
	}

	size := int(getFloatField(n.Action, "size", 256))
	if size < 64 {
		size = 64
	}
	if size > 2048 {
		size = 2048
	}

	level := parseRecoveryLevel(getStringField(n.Action, "recovery_level", ctx.Variables))

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	if err := skip2qr.WriteFile(payload, level, size, outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to generate qr code: %w", err)
	}

	var fileSize int64
	if st, err := os.Stat(outPath); err == nil {
		fileSize = st.Size()
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   "image/png",
		"mode":        mode,
		"content":     payload,
		"size":        size,
		"size_bytes":  fileSize,
	}), nil
}

func (n *QRCodeNode) executeDecode(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open image '%s': %w", filePath, err)
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to decode image '%s': %w", filePath, err)
	}

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	codes, err := goqr.Recognize(img)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to decode qr code from '%s': %w", filePath, err)
	}
	if len(codes) == 0 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("no qr code found in '%s'", filePath)
	}

	allTexts := make([]string, 0, len(codes))
	for _, c := range codes {
		allTexts = append(allTexts, string(c.Payload))
	}

	return jsonResult(map[string]any{
		"file_path": filePath,
		"text":      allTexts[0],
		"codes":     allTexts,
		"count":     len(allTexts),
		"format":    "QR_CODE",
	}), nil
}

func parseRecoveryLevel(raw string) skip2qr.RecoveryLevel {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low":
		return skip2qr.Low
	case "high":
		return skip2qr.High
	case "highest":
		return skip2qr.Highest
	default:
		return skip2qr.Medium
	}
}

func escapeWifi(s string) string {
	return strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`).Replace(s)
}

func isStopped(ctx *node.NodeContext) bool {
	if ctx == nil {
		return false
	}
	if ctx.Stop != nil {
		select {
		case <-ctx.Stop:
			return true
		default:
		}
	}
	if ctx.Context != nil {
		select {
		case <-ctx.Context.Done():
			return true
		default:
		}
	}
	return false
}

func getStringField(action node.Action, key string, vars map[string]any) string {
	raw, _ := node.FieldValue(action, key).(string)
	return strings.TrimSpace(node.ParseTemplate(raw, vars))
}

func getFloatField(action node.Action, key string, fallback float64) float64 {
	switch v := node.FieldValue(action, key).(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return fallback
}

func ensureParentDir(filePath string) error {
	dir := filepath.Dir(filePath)
	if dir == "" || dir == "." {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}

func jsonResult(data map[string]any) node.NodeExecutionResult {
	return node.NodeExecutionResult{
		Handle:   "success",
		Response: data,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}
}
