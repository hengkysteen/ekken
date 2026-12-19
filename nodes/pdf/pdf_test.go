package pdfnode

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ekken/internal/features/workflow/node"
)

func newTestContext() *node.NodeContext {
	ctx := context.Background()
	return &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
	}
}

func writeTestPNG(t *testing.T, path string, col color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

// writeMinimalTextPDF writes a valid multi-page PDF with Helvetica text streams so extract_text can be tested without external binaries.
func writeMinimalTextPDF(t *testing.T, path string, pages []string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")

	// Object numbering:
	// 1: Catalog
	// 2: Pages
	// 3: Font (Helvetica)
	// For each page i (0-based):
	//   pageObj = 4 + i*2
	//   contentObj = 5 + i*2
	totalObjs := 3 + len(pages)*2
	offsets := make([]int, totalObjs+1)

	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")

	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+i*2))
	}
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")

	for i, text := range pages {
		pageObj := 4 + i*2
		contentObj := 5 + i*2
		escaped := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(text)
		stream := fmt.Sprintf("BT /F1 18 Tf 72 720 Td (%s) Tj ET", escaped)

		writeObj(pageObj, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentObj))
		writeObj(contentObj, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", totalObjs+1)
	for i := 1; i <= totalObjs; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefPos)

	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write minimal pdf: %v", err)
	}
}

func TestPDFNodeRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("pdf")
	if !ok {
		t.Fatal("expected 'pdf' node to be registered")
	}
	expected := map[string]bool{
		"extract_text":  false,
		"info":          false,
		"merge":         false,
		"split":         false,
		"images_to_pdf": false,
		"from_html":     false,
		"watermark":     false,
	}
	for _, act := range spec.Actions {
		if _, exists := expected[act.Type]; exists {
			expected[act.Type] = true
		}
	}
	for name, found := range expected {
		if !found {
			t.Errorf("expected action '%s' to be registered", name)
		}
	}
}

func TestPDFExtractTextAndInfo(t *testing.T) {
	tmpDir := t.TempDir()
	pdfPath := filepath.Join(tmpDir, "sample.pdf")
	writeMinimalTextPDF(t, pdfPath, []string{
		"Invoice Number INV-2026-001",
		"Total Amount Due USD 1500",
		"Thank you for your business",
	})

	// 1. Info
	infoNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":      "info",
		"file_path": pdfPath,
	})}
	infoRes, err := infoNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("info failed: %v", err)
	}
	if infoRes.Handle != "success" {
		t.Fatalf("expected success handle, got %s", infoRes.Handle)
	}
	infoMap := infoRes.Response.(map[string]any)
	if infoMap["page_count"] != 3 {
		t.Fatalf("expected 3 pages, got %v", infoMap["page_count"])
	}

	// 2. Extract all pages
	extractAll := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":      "extract_text",
		"file_path": pdfPath,
	})}
	resAll, err := extractAll.Execute(newTestContext())
	if err != nil {
		t.Fatalf("extract_text all failed: %v", err)
	}
	allMap := resAll.Response.(map[string]any)
	allText, _ := allMap["text"].(string)
	if !strings.Contains(allText, "INV-2026-001") || !strings.Contains(allText, "USD 1500") || !strings.Contains(allText, "Thank you") {
		t.Fatalf("unexpected extracted text: %q", allText)
	}

	// 3. Extract specific page range (page 2 only)
	extractPage2 := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":      "extract_text",
		"file_path": pdfPath,
		"pages":     "2",
	})}
	resP2, err := extractPage2.Execute(newTestContext())
	if err != nil {
		t.Fatalf("extract_text page 2 failed: %v", err)
	}
	p2Map := resP2.Response.(map[string]any)
	p2Text, _ := p2Map["text"].(string)
	if !strings.Contains(p2Text, "USD 1500") || strings.Contains(p2Text, "INV-2026-001") {
		t.Fatalf("expected only page 2 text, got: %q", p2Text)
	}
}

func TestPDFMergeSplitWatermarkAndImages(t *testing.T) {
	tmpDir := t.TempDir()
	img1 := filepath.Join(tmpDir, "img1.png")
	img2 := filepath.Join(tmpDir, "img2.png")
	writeTestPNG(t, img1, color.RGBA{R: 220, G: 60, B: 60, A: 255})
	writeTestPNG(t, img2, color.RGBA{R: 60, G: 120, B: 220, A: 255})

	// 1. images_to_pdf
	imgPDF := filepath.Join(tmpDir, "from_images.pdf")
	imgNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":        "images_to_pdf",
		"image_paths": img1 + ", " + img2,
		"output_path": imgPDF,
	})}
	imgRes, err := imgNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("images_to_pdf failed: %v", err)
	}
	imgMap := imgRes.Response.(map[string]any)
	if imgMap["output_path"] != imgPDF || imgMap["page_count"] != 2 {
		t.Fatalf("unexpected images_to_pdf response: %+v", imgMap)
	}

	// 2. merge (2-page image PDF + 1-page text PDF = 3 pages)
	textPDF := filepath.Join(tmpDir, "cover.pdf")
	writeMinimalTextPDF(t, textPDF, []string{"Cover Page Document"})
	mergedPDF := filepath.Join(tmpDir, "merged.pdf")
	mergeNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":        "merge",
		"file_paths":  []string{textPDF, imgPDF},
		"output_path": mergedPDF,
	})}
	mergeRes, err := mergeNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("merge failed: %v", err)
	}
	mergeMap := mergeRes.Response.(map[string]any)
	if mergeMap["output_path"] != mergedPDF || mergeMap["page_count"] != 3 {
		t.Fatalf("unexpected merge response: %+v", mergeMap)
	}

	// 3. split (range mode: pages 1-2 -> single PDF)
	splitRangePDF := filepath.Join(tmpDir, "split_range.pdf")
	splitRangeNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":        "split",
		"file_path":   mergedPDF,
		"mode":        "range",
		"pages":       "1-2",
		"output_path": splitRangePDF,
	})}
	splitRangeRes, err := splitRangeNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("split range failed: %v", err)
	}
	srMap := splitRangeRes.Response.(map[string]any)
	if srMap["output_path"] != splitRangePDF || srMap["page_count"] != 2 {
		t.Fatalf("unexpected split range response: %+v", srMap)
	}

	// 4. split (pages mode: every 1 page -> folder with 3 files)
	splitDir := filepath.Join(tmpDir, "split_pages")
	splitPagesNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":        "split",
		"file_path":   mergedPDF,
		"mode":        "pages",
		"span":        1,
		"output_path": splitDir,
	})}
	splitPagesRes, err := splitPagesNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("split pages failed: %v", err)
	}
	spMap := splitPagesRes.Response.(map[string]any)
	if spMap["file_count"] != 3 {
		t.Fatalf("expected 3 split files, got %+v", spMap)
	}

	// 5. watermark
	watermarkedPDF := filepath.Join(tmpDir, "watermarked.pdf")
	wmNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":        "watermark",
		"file_path":   mergedPDF,
		"text":        "PAID",
		"output_path": watermarkedPDF,
		"opacity":     0.35,
		"font_size":   48,
		"rotation":    45,
		"color":       "#CC0000",
		"on_top":      true,
	})}
	wmRes, err := wmNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("watermark failed: %v", err)
	}
	wmMap := wmRes.Response.(map[string]any)
	if wmMap["output_path"] != watermarkedPDF || wmMap["page_count"] != 3 {
		t.Fatalf("unexpected watermark response: %+v", wmMap)
	}
}

func TestPDFFromHTML(t *testing.T) {
	tmpDir := t.TempDir()
	outPDF := filepath.Join(tmpDir, "invoice.pdf")

	htmlNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":        "from_html",
		"html":        "<!doctype html><html><body><h1>Invoice #INV-998</h1><p>Customer: Acme Corp</p><p>Total: Rp 2.500.000</p></body></html>",
		"output_path": outPDF,
		"paper_size":  "A4",
	})}
	res, err := htmlNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("from_html failed: %v", err)
	}
	resMap := res.Response.(map[string]any)
	if resMap["output_path"] != outPDF || resMap["page_count"] != 1 {
		t.Fatalf("unexpected from_html response: %+v", resMap)
	}

	// Verify generated PDF is readable and contains rendered text
	extractNode := &PDFNode{Action: node.ActionFromMap(map[string]any{
		"type":      "extract_text",
		"file_path": outPDF,
	})}
	extRes, err := extractNode.Execute(newTestContext())
	if err != nil {
		t.Fatalf("extract_text on from_html output failed: %v", err)
	}
	extText, _ := extRes.Response.(map[string]any)["text"].(string)
	if !strings.Contains(extText, "INV-998") || !strings.Contains(extText, "Acme Corp") {
		t.Fatalf("expected rendered invoice text in PDF, got: %q", extText)
	}
}

func TestPDFErrorAndStopHandling(t *testing.T) {
	stopCh := make(chan struct{})
	close(stopCh)
	stoppedCtx := &node.NodeContext{
		Stop:    stopCh,
		Context: context.Background(),
	}
	n := &PDFNode{Action: node.ActionFromMap(map[string]any{"type": "info"})}
	if _, err := n.Execute(stoppedCtx); err != node.ErrNodeStopped {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}

	// Missing required field
	res, err := n.Execute(newTestContext())
	if err == nil || res.Handle != "error" {
		t.Fatalf("expected error handle for missing file_path, got handle=%s err=%v", res.Handle, err)
	}
}
