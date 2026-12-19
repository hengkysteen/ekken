package pdfnode

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

func (n *PDFNode) executeFromHTML(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	htmlContent := getStringField(n.Action, "html", ctx.Variables)
	htmlFile := getStringField(n.Action, "html_file", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)

	if htmlContent == "" && htmlFile == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("either html or html_file is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}
	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	var targetURL string
	if htmlContent != "" {
		tmpFile, err := os.CreateTemp("", "ekken-pdf-*.html")
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create temp html file: %w", err)
		}
		tmpPath := tmpFile.Name()
		defer os.Remove(tmpPath)

		if _, err := tmpFile.WriteString(htmlContent); err != nil {
			tmpFile.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to write temp html file: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to close temp html file: %w", err)
		}
		targetURL = filePathToURL(tmpPath)
	} else {
		absPath, err := filepath.Abs(htmlFile)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to resolve html_file path: %w", err)
		}
		if _, err := os.Stat(absPath); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("html_file not found: %w", err)
		}
		targetURL = filePathToURL(absPath)
	}

	paperSize := strings.ToLower(getStringField(n.Action, "paper_size", ctx.Variables))
	paperWidth, paperHeight := paperDimensionsInches(paperSize)
	landscape := getBoolField(n.Action, "landscape", false)
	printBackground := getBoolField(n.Action, "print_background", true)
	margin := getFloatField(n.Action, "margin", 0.4)
	if margin < 0 {
		margin = 0
	}

	parentCtx := ctx.Context
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	execCtx, cancelTimeout := context.WithTimeout(parentCtx, 60*time.Second)
	defer cancelTimeout()

	allocOpts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-sandbox", true),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(execCtx, allocOpts...)
	defer cancelAlloc()

	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()

	var pdfBuf []byte
	err := chromedp.Run(browserCtx,
		chromedp.Navigate(targetURL),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.ActionFunc(func(c context.Context) error {
			buf, _, err := page.PrintToPDF().
				WithPrintBackground(printBackground).
				WithLandscape(landscape).
				WithPaperWidth(paperWidth).
				WithPaperHeight(paperHeight).
				WithMarginTop(margin).
				WithMarginBottom(margin).
				WithMarginLeft(margin).
				WithMarginRight(margin).
				Do(c)
			if err != nil {
				return err
			}
			pdfBuf = buf
			return nil
		}),
	)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to render html to pdf: %w", err)
	}

	if err := os.WriteFile(outPath, pdfBuf, 0o644); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to save pdf '%s': %w", outPath, err)
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   "application/pdf",
		"size_bytes":  len(pdfBuf),
		"page_count":  countPagesSafe(parentCtx, outPath),
	}), nil
}

func paperDimensionsInches(size string) (width, height float64) {
	switch size {
	case "letter":
		return 8.5, 11.0
	case "legal":
		return 8.5, 14.0
	default: // A4
		return 8.27, 11.69
	}
}

func filePathToURL(path string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}
