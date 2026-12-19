package pdfnode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ekken/internal/features/workflow/node"

	ledongpdf "github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func (n *PDFNode) executeExtractText(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	pagesSpec := getStringField(n.Action, "pages", ctx.Variables)

	f, r, err := ledongpdf.Open(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open pdf '%s': %w", filePath, err)
	}
	defer f.Close()

	totalPages := r.NumPage()
	selectedPages, err := parsePageRange(pagesSpec, totalPages)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	pageTexts := make([]map[string]any, 0, len(selectedPages))
	var combined strings.Builder

	for idx, pageNum := range selectedPages {
		select {
		case <-ctx.Stop:
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		default:
		}

		p := r.Page(pageNum)
		if p.V.IsNull() {
			continue
		}
		text, err := p.GetPlainText(nil)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to extract text from page %d: %w", pageNum, err)
		}
		cleaned := strings.TrimSpace(text)
		pageTexts = append(pageTexts, map[string]any{
			"page": pageNum,
			"text": cleaned,
		})
		if idx > 0 && cleaned != "" && combined.Len() > 0 {
			combined.WriteString("\n\n")
		}
		combined.WriteString(cleaned)
	}

	return jsonResult(map[string]any{
		"file_path":       filePath,
		"total_pages":     totalPages,
		"extracted_pages": len(pageTexts),
		"text":            combined.String(),
		"pages":           pageTexts,
	}), nil
}

func (n *PDFNode) executeInfo(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}

	stat, err := os.Stat(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to stat pdf '%s': %w", filePath, err)
	}
	if stat.IsDir() {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("'%s' is a directory, expected a PDF file", filePath)
	}

	f, err := os.Open(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open pdf '%s': %w", filePath, err)
	}
	defer f.Close()

	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}

	info, err := api.PDFInfo(runCtx, f, filepath.Base(filePath), nil, false, newPDFCPUConfig())
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to read pdf info: %w", err)
	}

	return jsonResult(map[string]any{
		"file_path":         filePath,
		"file_name":         filepath.Base(filePath),
		"size_bytes":        stat.Size(),
		"page_count":        info.PageCount,
		"version":           info.Version,
		"title":             info.Title,
		"author":            info.Author,
		"subject":           info.Subject,
		"creator":           info.Creator,
		"producer":          info.Producer,
		"creation_date":     info.CreationDate,
		"modification_date": info.ModificationDate,
		"keywords":          info.Keywords,
		"encrypted":         info.Encrypted,
	}), nil
}
