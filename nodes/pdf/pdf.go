package pdfnode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func newPDFCPUConfig() *model.Configuration {
	return model.NewStatelessConfiguration()
}

type PDFNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "pdf",
				Label:       "PDF",
				Icon:        "https://www.svgrepo.com/show/368883/pdf.svg",
				Tags:        []string{"Documents"},
				Description: "Extract text, inspect metadata, merge, split, convert images or HTML to PDF, and stamp watermarks.",
			},
			DefaultAction: "extract_text",
			Actions: []node.Action{
				{
					Type:         "extract_text",
					Label:        "Extract Text",
					Description:  "Extract plain text from all pages or a specific page range of a PDF",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "PDF File"},
						{Key: "pages", Type: "string", Default: "", Label: "Page Range"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/document.pdf",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "pages", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder": "e.g. 1-3 or 1,3,5",
								"helper":      "Optional. 1-indexed page numbers or ranges separated by commas (leave empty for all pages).",
							}},
						},
					},
				},
				{
					Type:         "info",
					Label:        "Get Info",
					Description:  "Read PDF metadata (page count, title, author, subject, size)",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "PDF File"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/document.pdf",
								"native_file_picker": true,
							}},
						},
					},
				},
				{
					Type:         "merge",
					Label:        "Merge PDFs",
					Description:  "Combine multiple PDF files into a single PDF",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_paths", Type: "string", Required: true, Label: "PDF Files"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output PDF Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_paths", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                 "/tmp/a.pdf, /tmp/b.pdf",
								"helper":                      "Comma-separated, newline-separated, or JSON array of PDF paths",
								"native_file_picker":          true,
								"native_file_picker_multiple": true,
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/merged.pdf",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "merged.pdf",
							}},
						},
					},
				},
				{
					Type:         "split",
					Label:        "Split PDF",
					Description:  "Extract a page range to one PDF or split into individual page files",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "PDF File"},
						{Key: "mode", Type: "string", Default: "range", Label: "Split Mode", Options: []map[string]string{
							{"label": "Extract Page Range (single PDF)", "value": "range"},
							{"label": "Split Every N Pages (into folder)", "value": "pages"},
						}},
						{Key: "pages", Type: "string", Default: "1", Label: "Page Range"},
						{Key: "span", Type: "number", Default: 1, Label: "Pages Per File"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/document.pdf",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "mode", Component: "select", Flex: 12},
							{Key: "pages", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": "e.g. 1-3 or 1,4",
								"visible_if":  map[string]any{"field": "mode", "values": []string{"range"}},
							}},
							{Key: "span", Component: "number", Flex: 12, Options: map[string]any{
								"min":        1,
								"step":       1,
								"visible_if": map[string]any{"field": "mode", "values": []string{"pages"}},
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                  "/tmp/split.pdf (range) or /tmp/split_pages/ (pages)",
								"helper":                       "File path for range mode, or output folder for pages mode",
								"native_file_picker_directory": true,
							}},
						},
					},
				},
				{
					Type:         "images_to_pdf",
					Label:        "Images to PDF",
					Description:  "Combine one or more JPG/PNG images into a single PDF",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "image_paths", Type: "string", Required: true, Label: "Image Files"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output PDF Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "image_paths", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                 "/tmp/img1.png, /tmp/img2.jpg",
								"helper":                      "Comma-separated, newline-separated, or JSON array of image paths",
								"native_file_picker":          true,
								"native_file_picker_multiple": true,
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/images.pdf",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "images.pdf",
							}},
						},
					},
				},
				{
					Type:         "from_html",
					Label:        "HTML to PDF",
					Description:  "Render HTML + CSS into a PDF file via headless Chrome",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "html", Type: "string", Default: "", Label: "HTML Content"},
						{Key: "html_file", Type: "string", Default: "", Label: "HTML File Path"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output PDF Path"},
						{Key: "paper_size", Type: "string", Default: "A4", Label: "Paper Size", Options: []map[string]string{
							{"label": "A4 (210 x 297 mm)", "value": "A4"},
							{"label": "Letter (8.5 x 11 in)", "value": "Letter"},
							{"label": "Legal (8.5 x 14 in)", "value": "Legal"},
						}},
						{Key: "landscape", Type: "boolean", Default: false, Label: "Landscape"},
						{Key: "print_background", Type: "boolean", Default: true, Label: "Print Background"},
						{Key: "margin", Type: "number", Default: 0.4, Label: "Margin"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "html", Component: "textarea", Flex: 24, Options: map[string]any{
								"rows":        6,
								"placeholder": "<html><body><h1>Invoice #001</h1></body></html>",
							}},
						},
						{
							{Key: "html_file", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/template.html",
								"helper":             "Optional. Used if HTML Content is empty.",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/document.pdf",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "document.pdf",
							}},
						},
						{
							{Key: "paper_size", Component: "select", Flex: 12},
							{Key: "margin", Component: "number", Flex: 12, Options: map[string]any{
								"min":    0,
								"max":    3,
								"step":   0.1,
								"helper": "Page margin in inches",
							}},
						},
						{
							{Key: "landscape", Component: "switch", Flex: 12},
							{Key: "print_background", Component: "switch", Flex: 12},
						},
					},
				},
				{
					Type:         "watermark",
					Label:        "Watermark",
					Description:  "Stamp a text watermark (e.g. PAID, DRAFT, CONFIDENTIAL) onto PDF pages",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "PDF File"},
						{Key: "text", Type: "string", Required: true, Label: "Watermark Text", Default: "CONFIDENTIAL"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output PDF Path"},
						{Key: "pages", Type: "string", Default: "", Label: "Page Range"},
						{Key: "opacity", Type: "number", Default: 0.3, Label: "Opacity"},
						{Key: "font_size", Type: "number", Default: 48, Label: "Font Size"},
						{Key: "rotation", Type: "number", Default: 45, Label: "Rotation"},
						{Key: "color", Type: "string", Default: "#808080", Label: "Color"},
						{Key: "on_top", Type: "boolean", Default: true, Label: "Stamp On Top"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/input.pdf",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "text", Component: "input", Flex: 14, Options: map[string]any{"placeholder": "PAID / DRAFT / CONFIDENTIAL"}},
							{Key: "pages", Component: "input", Flex: 10, Options: map[string]any{
								"placeholder": "e.g. 1-2",
								"helper":      "Optional. Leave empty to stamp all pages.",
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/watermarked.pdf",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "watermarked.pdf",
							}},
						},
						{
							{Key: "font_size", Component: "number", Flex: 6, Options: map[string]any{"min": 6, "max": 200, "step": 2, "helper": "Font size in points (pt)"}},
							{Key: "opacity", Component: "number", Flex: 6, Options: map[string]any{"min": 0.05, "max": 1, "step": 0.05, "helper": "Transparency (0.1 - 1.0)"}},
							{Key: "rotation", Component: "number", Flex: 6, Options: map[string]any{"min": -180, "max": 180, "step": 5, "helper": "Rotation angle in degrees"}},
							{Key: "color", Component: "colorPicker", Flex: 6},
						},
						{
							{Key: "on_top", Component: "switch", Flex: 24},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &PDFNode{Action: action}
		},
	})
}

func (n *PDFNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}

	switch n.Action.Type {
	case "extract_text":
		return n.executeExtractText(ctx)
	case "info":
		return n.executeInfo(ctx)
	case "merge":
		return n.executeMerge(ctx)
	case "split":
		return n.executeSplit(ctx)
	case "images_to_pdf":
		return n.executeImagesToPDF(ctx)
	case "from_html":
		return n.executeFromHTML(ctx)
	case "watermark":
		return n.executeWatermark(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown pdf action: %s", n.Action.Type)
	}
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

// parseFilePaths accepts a []string, []any, JSON string array, newline-separated, or comma-separated path list.
func parseFilePaths(action node.Action, key string, vars map[string]any) ([]string, error) {
	val := node.FieldValue(action, key)
	if val == nil {
		return nil, fmt.Errorf("%s is required", key)
	}

	var out []string
	switch v := val.(type) {
	case []string:
		for _, item := range v {
			p := strings.TrimSpace(node.ParseTemplate(item, vars))
			if p != "" {
				out = append(out, p)
			}
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				p := strings.TrimSpace(node.ParseTemplate(s, vars))
				if p != "" {
					out = append(out, p)
				}
			}
		}
	case string:
		resolved := strings.TrimSpace(node.ParseTemplate(v, vars))
		if resolved == "" {
			return nil, fmt.Errorf("%s is required", key)
		}
		if strings.HasPrefix(resolved, "[") {
			var arr []string
			if err := json.Unmarshal([]byte(resolved), &arr); err == nil {
				for _, item := range arr {
					if p := strings.TrimSpace(item); p != "" {
						out = append(out, p)
					}
				}
			}
		}
		if len(out) == 0 {
			var parts []string
			if strings.Contains(resolved, "\n") {
				parts = strings.Split(resolved, "\n")
			} else {
				parts = strings.Split(resolved, ",")
			}
			for _, part := range parts {
				p := strings.TrimSpace(strings.Trim(part, `"'`))
				if p != "" {
					out = append(out, p)
				}
			}
		}
	default:
		return nil, fmt.Errorf("invalid %s format", key)
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("%s must contain at least one file path", key)
	}
	return out, nil
}

// parsePageRange parses 1-indexed page ranges like "1-3", "1,3,5", or "2-" against totalPages.
// If rangeStr is empty, returns all pages 1..totalPages.
func parsePageRange(rangeStr string, totalPages int) ([]int, error) {
	if totalPages <= 0 {
		return nil, fmt.Errorf("pdf has no pages")
	}
	trimmed := strings.TrimSpace(rangeStr)
	if trimmed == "" {
		pages := make([]int, totalPages)
		for i := 0; i < totalPages; i++ {
			pages[i] = i + 1
		}
		return pages, nil
	}

	seen := make(map[int]bool)
	parts := strings.Split(trimmed, ",")
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if strings.Contains(token, "-") {
			bounds := strings.SplitN(token, "-", 2)
			startStr := strings.TrimSpace(bounds[0])
			endStr := strings.TrimSpace(bounds[1])

			start := 1
			if startStr != "" {
				v, err := strconv.Atoi(startStr)
				if err != nil {
					return nil, fmt.Errorf("invalid page number '%s'", startStr)
				}
				start = v
			}

			end := totalPages
			if endStr != "" {
				v, err := strconv.Atoi(endStr)
				if err != nil {
					return nil, fmt.Errorf("invalid page number '%s'", endStr)
				}
				end = v
			}

			if start < 1 || end < 1 || start > end || start > totalPages {
				return nil, fmt.Errorf("invalid page range '%s' for %d-page document", token, totalPages)
			}
			if end > totalPages {
				end = totalPages
			}
			for p := start; p <= end; p++ {
				seen[p] = true
			}
		} else {
			p, err := strconv.Atoi(token)
			if err != nil || p < 1 || p > totalPages {
				return nil, fmt.Errorf("invalid page number '%s' for %d-page document", token, totalPages)
			}
			seen[p] = true
		}
	}

	if len(seen) == 0 {
		return nil, fmt.Errorf("no valid pages selected")
	}

	pages := make([]int, 0, len(seen))
	for p := range seen {
		pages = append(pages, p)
	}
	sort.Ints(pages)
	return pages, nil
}

func parsePageSelectionArg(rangeStr string) []string {
	trimmed := strings.TrimSpace(rangeStr)
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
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
