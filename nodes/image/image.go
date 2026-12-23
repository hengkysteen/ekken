package imagenode

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"
)

type ImageNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "image",
				Label:       "Image",
				Icon:        "https://api.iconify.design/mdi/image-edit-outline.svg",
				Tags:        []string{"Media"},
				Description: "Resize, crop, convert (JPG/PNG/WebP), watermark, add text overlay, and inspect local images.",
			},
			DefaultAction: "resize",
			Actions: []node.Action{
				{
					Type:         "resize",
					Label:        "Resize",
					Description:  "Resize image width/height with optional aspect ratio preservation",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
						{Key: "width", Type: "number", Default: 0, Label: "Width (px)"},
						{Key: "height", Type: "number", Default: 0, Label: "Height (px)"},
						{Key: "keep_aspect_ratio", Type: "boolean", Default: true, Label: "Keep Aspect Ratio"},
						{Key: "quality", Type: "number", Default: 90, Label: "Quality"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/photo.jpg",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "width", Component: "number", Flex: 8, Options: map[string]any{"min": 0, "step": 10, "helper": "0 = auto from height"}},
							{Key: "height", Component: "number", Flex: 8, Options: map[string]any{"min": 0, "step": 10, "helper": "0 = auto from width"}},
							{Key: "quality", Component: "number", Flex: 8, Options: map[string]any{"min": 1, "max": 100, "step": 5, "helper": "Output quality (1 - 100)"}},
						},
						{
							{Key: "keep_aspect_ratio", Component: "switch", Flex: 24},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/resized.jpg",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "resized.jpg",
							}},
						},
					},
				},
				{
					Type:         "crop",
					Label:        "Crop",
					Description:  "Crop custom bounds or social media aspect ratio presets (1:1, 4:5, 9:16, 16:9)",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
						{Key: "preset", Type: "string", Default: "1:1", Label: "Crop Preset", Options: []map[string]string{
							{"label": "Square (1:1)", "value": "1:1"},
							{"label": "Portrait Feed (4:5)", "value": "4:5"},
							{"label": "Story / Reel (9:16)", "value": "9:16"},
							{"label": "Widescreen (16:9)", "value": "16:9"},
							{"label": "Custom Bounds", "value": "custom"},
						}},
						{Key: "anchor", Type: "string", Default: "center", Label: "Anchor", Options: []map[string]string{
							{"label": "Center", "value": "center"},
							{"label": "Top", "value": "top"},
							{"label": "Bottom", "value": "bottom"},
							{"label": "Left", "value": "left"},
							{"label": "Right", "value": "right"},
						}},
						{Key: "x", Type: "number", Default: 0, Label: "X (px)"},
						{Key: "y", Type: "number", Default: 0, Label: "Y (px)"},
						{Key: "width", Type: "number", Default: 0, Label: "Width (px)"},
						{Key: "height", Type: "number", Default: 0, Label: "Height (px)"},
						{Key: "quality", Type: "number", Default: 90, Label: "Quality"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/photo.jpg",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "preset", Component: "select", Flex: 12},
							{Key: "anchor", Component: "select", Flex: 12, Options: map[string]any{
								"visible_if": map[string]any{"field": "preset", "values": []string{"1:1", "4:5", "9:16", "16:9"}},
							}},
						},
						{
							{Key: "x", Component: "number", Flex: 6, Options: map[string]any{"min": 0, "visible_if": map[string]any{"field": "preset", "values": []string{"custom"}}}},
							{Key: "y", Component: "number", Flex: 6, Options: map[string]any{"min": 0, "visible_if": map[string]any{"field": "preset", "values": []string{"custom"}}}},
							{Key: "width", Component: "number", Flex: 6, Options: map[string]any{"min": 1, "visible_if": map[string]any{"field": "preset", "values": []string{"custom"}}}},
							{Key: "height", Component: "number", Flex: 6, Options: map[string]any{"min": 1, "visible_if": map[string]any{"field": "preset", "values": []string{"custom"}}}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":                        "/tmp/cropped.jpg",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "cropped.jpg",
							}},
							{Key: "quality", Component: "number", Flex: 8, Options: map[string]any{"min": 1, "max": 100, "step": 5, "helper": "Output quality (1 - 100)"}},
						},
					},
				},
				{
					Type:         "convert",
					Label:        "Convert",
					Description:  "Convert between JPG, PNG, and WebP with quality/compression control",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
						{Key: "format", Type: "string", Default: "webp", Label: "Target Format", Options: []map[string]string{
							{"label": "WebP (.webp)", "value": "webp"},
							{"label": "JPEG (.jpg)", "value": "jpg"},
							{"label": "PNG (.png)", "value": "png"},
						}},
						{Key: "quality", Type: "number", Default: 85, Label: "Quality"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/photo.png",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "format", Component: "select", Flex: 12},
							{Key: "quality", Component: "number", Flex: 12, Options: map[string]any{"min": 1, "max": 100, "step": 5, "helper": "Output quality (1 - 100)"}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/converted.webp",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "converted.webp",
							}},
						},
					},
				},
				{
					Type:         "watermark",
					Label:        "Watermark",
					Description:  "Overlay a logo image or text watermark with configurable position and opacity",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
						{Key: "watermark_type", Type: "string", Default: "text", Label: "Watermark Type", Options: []map[string]string{
							{"label": "Text", "value": "text"},
							{"label": "Logo Image", "value": "logo"},
						}},
						{Key: "text", Type: "string", Default: "", Label: "Watermark Text"},
						{Key: "logo_path", Type: "string", Default: "", Label: "Logo Image Path"},
						{Key: "position", Type: "string", Default: "bottom-right", Label: "Position", Options: []map[string]string{
							{"label": "Bottom Right", "value": "bottom-right"},
							{"label": "Bottom Left", "value": "bottom-left"},
							{"label": "Top Right", "value": "top-right"},
							{"label": "Top Left", "value": "top-left"},
							{"label": "Center", "value": "center"},
						}},
						{Key: "opacity", Type: "number", Default: 0.45, Label: "Opacity"},
						{Key: "font_size", Type: "number", Default: 32, Label: "Font Size"},
						{Key: "color", Type: "string", Default: "#FFFFFF", Label: "Text Color"},
						{Key: "scale", Type: "number", Default: 0.2, Label: "Logo Scale"},
						{Key: "margin", Type: "number", Default: 20, Label: "Margin"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/photo.jpg",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "watermark_type", Component: "select", Flex: 12},
							{Key: "position", Component: "select", Flex: 12},
						},
						{
							{Key: "text", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder": "e.g. © 2026 My Brand",
								"visible_if":  map[string]any{"field": "watermark_type", "values": []string{"text"}},
							}},
							{Key: "logo_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/logo.png",
								"native_file_picker": true,
								"visible_if":         map[string]any{"field": "watermark_type", "values": []string{"logo"}},
							}},
						},
						{
							{Key: "opacity", Component: "number", Flex: 6, Options: map[string]any{"min": 0.05, "max": 1, "step": 0.05, "helper": "Transparency (0.05 - 1.0)"}},
							{Key: "margin", Component: "number", Flex: 6, Options: map[string]any{"min": 0, "step": 4, "helper": "Edge margin in pixels (px)"}},
							{Key: "font_size", Component: "number", Flex: 6, Options: map[string]any{"min": 8, "max": 200, "helper": "Font size in pixels (px)", "visible_if": map[string]any{"field": "watermark_type", "values": []string{"text"}}}},
							{Key: "color", Component: "colorPicker", Flex: 6, Options: map[string]any{"visible_if": map[string]any{"field": "watermark_type", "values": []string{"text"}}}},
							{Key: "scale", Component: "number", Flex: 12, Options: map[string]any{"min": 0.05, "max": 1, "step": 0.05, "helper": "Logo width ratio relative to image (0.05 - 1.0)", "visible_if": map[string]any{"field": "watermark_type", "values": []string{"logo"}}}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/watermarked.png",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "watermarked.png",
							}},
						},
					},
				},
				{
					Type:         "text_overlay",
					Label:        "Text Overlay",
					Description:  "Render title or label text with optional backdrop banner on top of an image",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
						{Key: "text", Type: "string", Required: true, Label: "Text"},
						{Key: "position", Type: "string", Default: "bottom", Label: "Position", Options: []map[string]string{
							{"label": "Bottom Banner", "value": "bottom"},
							{"label": "Top Banner", "value": "top"},
							{"label": "Center", "value": "center"},
						}},
						{Key: "font_size", Type: "number", Default: 36, Label: "Font Size"},
						{Key: "color", Type: "string", Default: "#FFFFFF", Label: "Text Color"},
						{Key: "bg_color", Type: "string", Default: "#000000", Label: "Background Color"},
						{Key: "bg_opacity", Type: "number", Default: 0.55, Label: "Backdrop Opacity"},
						{Key: "padding", Type: "number", Default: 16, Label: "Padding"},
						{Key: "bold", Type: "boolean", Default: true, Label: "Bold Font"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/photo.jpg",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "text", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "FLASH SALE 50% OFF"}},
							{Key: "position", Component: "select", Flex: 8},
						},
						{
							{Key: "font_size", Component: "number", Flex: 6, Options: map[string]any{"min": 8, "max": 200, "helper": "Font size in pixels (px)"}},
							{Key: "padding", Component: "number", Flex: 6, Options: map[string]any{"min": 0, "max": 120, "helper": "Banner padding in pixels (px)"}},
							{Key: "color", Component: "colorPicker", Flex: 6},
							{Key: "bg_color", Component: "colorPicker", Flex: 6},
						},
						{
							{Key: "bg_opacity", Component: "number", Flex: 12, Options: map[string]any{"min": 0, "max": 1, "step": 0.05, "helper": "Background banner opacity (0 - 1)"}},
							{Key: "bold", Component: "switch", Flex: 12},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/labeled.png",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "labeled.png",
							}},
						},
					},
				},
				{
					Type:         "info",
					Label:        "Get Info",
					Description:  "Return image dimensions (width, height), format, and file size",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Image File"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/photo.jpg",
								"native_file_picker": true,
							}},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &ImageNode{Action: action}
		},
	})
}

func (n *ImageNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	switch n.Action.Type {
	case "resize":
		return n.executeResize(ctx)
	case "crop":
		return n.executeCrop(ctx)
	case "convert":
		return n.executeConvert(ctx)
	case "watermark":
		return n.executeWatermark(ctx)
	case "text_overlay":
		return n.executeTextOverlay(ctx)
	case "info":
		return n.executeInfo(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown image action: %s", n.Action.Type)
	}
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

func getBoolField(action node.Action, key string, fallback bool) bool {
	if b, ok := node.FieldValue(action, key).(bool); ok {
		return b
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
