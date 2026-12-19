package pdfnode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ekken/internal/features/workflow/node"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func (n *PDFNode) executeMerge(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	inFiles, err := parseFilePaths(n.Action, "file_paths", ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	if len(inFiles) < 2 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("merge requires at least 2 PDF files")
	}

	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}
	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}

	if err := api.MergeCreateFile(runCtx, inFiles, outPath, false, newPDFCPUConfig()); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to merge pdfs: %w", err)
	}

	pageCount := countPagesSafe(runCtx, outPath)
	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   "application/pdf",
		"input_count": len(inFiles),
		"page_count":  pageCount,
	}), nil
}

func (n *PDFNode) executeSplit(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	inFile := getStringField(n.Action, "file_path", ctx.Variables)
	if inFile == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}
	mode := strings.ToLower(getStringField(n.Action, "mode", ctx.Variables))
	if mode == "" {
		mode = "range"
	}

	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}

	switch mode {
	case "range":
		pagesStr := getStringField(n.Action, "pages", ctx.Variables)
		if pagesStr == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("pages is required for range mode")
		}
		if err := ensureParentDir(outPath); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
		}
		selectedPages := parsePageSelectionArg(pagesStr)
		if err := api.TrimFile(runCtx, inFile, outPath, selectedPages, newPDFCPUConfig()); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to extract pages '%s': %w", pagesStr, err)
		}
		return jsonResult(map[string]any{
			"output_path": outPath,
			"mime_type":   "application/pdf",
			"mode":        "range",
			"pages":       pagesStr,
			"page_count":  countPagesSafe(runCtx, outPath),
		}), nil

	case "pages":
		span := int(getFloatField(n.Action, "span", 1))
		if span < 1 {
			span = 1
		}
		if err := os.MkdirAll(outPath, 0o755); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
		}
		if err := api.SplitFile(runCtx, inFile, outPath, span, newPDFCPUConfig()); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to split pdf: %w", err)
		}

		entries, err := os.ReadDir(outPath)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to list split output files: %w", err)
		}
		basePrefix := strings.TrimSuffix(filepath.Base(inFile), filepath.Ext(inFile)) + "_"
		var files []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, basePrefix) && strings.HasSuffix(strings.ToLower(name), ".pdf") {
				files = append(files, filepath.Join(outPath, name))
			}
		}
		sort.Strings(files)

		resp := map[string]any{
			"output_dir": outPath,
			"mode":       "pages",
			"span":       span,
			"files":      files,
			"file_count": len(files),
		}
		if len(files) > 0 {
			resp["output_path"] = files[0]
			resp["mime_type"] = "application/pdf"
		}
		return jsonResult(resp), nil

	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown split mode '%s' (expected 'range' or 'pages')", mode)
	}
}

func (n *PDFNode) executeImagesToPDF(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	imgFiles, err := parseFilePaths(n.Action, "image_paths", ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}
	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	// ImportImagesFile appends to outPath if it already exists; remove stale output for deterministic runs.
	if _, err := os.Stat(outPath); err == nil {
		_ = os.Remove(outPath)
	}

	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}

	if err := api.ImportImagesFile(runCtx, imgFiles, outPath, nil, newPDFCPUConfig()); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to convert images to pdf: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   "application/pdf",
		"image_count": len(imgFiles),
		"page_count":  countPagesSafe(runCtx, outPath),
	}), nil
}

func (n *PDFNode) executeWatermark(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	inFile := getStringField(n.Action, "file_path", ctx.Variables)
	if inFile == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	text := getStringField(n.Action, "text", ctx.Variables)
	if text == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("watermark text is required")
	}
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}
	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	pagesStr := getStringField(n.Action, "pages", ctx.Variables)
	selectedPages := parsePageSelectionArg(pagesStr)

	opacity := getFloatField(n.Action, "opacity", 0.3)
	if opacity <= 0 || opacity > 1 {
		opacity = 0.3
	}
	fontSize := int(getFloatField(n.Action, "font_size", 48))
	if fontSize <= 0 {
		fontSize = 48
	}
	rotation := int(getFloatField(n.Action, "rotation", 45))
	color := getStringField(n.Action, "color", ctx.Variables)
	if color == "" {
		color = "#808080"
	}
	onTop := getBoolField(n.Action, "on_top", true)

	desc := fmt.Sprintf("font:Helvetica, points:%d, scale:1 abs, rot:%d, op:%.2f, fillc:%s, pos:c",
		fontSize, rotation, opacity, color)

	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}

	if err := api.AddTextWatermarksFile(runCtx, inFile, outPath, selectedPages, onTop, text, desc, newPDFCPUConfig()); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to apply watermark: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   "application/pdf",
		"text":        text,
		"page_count":  countPagesSafe(runCtx, outPath),
	}), nil
}

func countPagesSafe(ctx context.Context, pdfPath string) int {
	f, err := os.Open(pdfPath)
	if err != nil {
		return 0
	}
	defer f.Close()
	info, err := api.PDFInfo(ctx, f, filepath.Base(pdfPath), nil, false, newPDFCPUConfig())
	if err != nil || info == nil {
		return 0
	}
	return info.PageCount
}
