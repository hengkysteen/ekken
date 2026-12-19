package integration

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"
	_ "ekken/nodes"
)

func createReceiptPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 245, G: 248, B: 255, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create receipt png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode receipt png: %v", err)
	}
}

// TestIntegration_PDFInvoiceWorkflow exercises a real end-to-end finance/admin workflow:
// Trigger -> HTML Invoice to PDF -> Receipt Image to PDF -> Merge -> Watermark "PAID" ->
// Inspect Info -> Extract Text (page 1) -> If/Else Verification -> Split Cover Page.
func TestIntegration_PDFInvoiceWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
	receiptPNG := filepath.Join(tmpDir, "receipt.png")
	createReceiptPNG(t, receiptPNG)

	invoicePDF := filepath.Join(tmpDir, "invoice.pdf")
	receiptPDF := filepath.Join(tmpDir, "receipt.pdf")
	mergedPDF := filepath.Join(tmpDir, "invoice_package.pdf")
	paidPDF := filepath.Join(tmpDir, "invoice_package_paid.pdf")
	coverPDF := filepath.Join(tmpDir, "invoice_cover_only.pdf")

	invoiceHTML := `<!doctype html>
<html>
<head><meta charset="utf-8"><style>
body { font-family: Arial, sans-serif; padding: 24px; }
h1 { color: #1e293b; }
table { width: 100%; border-collapse: collapse; margin-top: 16px; }
th, td { border: 1px solid #cbd5e1; padding: 8px; text-align: left; }
</style></head>
<body>
  <h1>INVOICE #INV-2026-088</h1>
  <p>Billed To: PT Nusantara Maju</p>
  <table>
    <tr><th>Item</th><th>Amount</th></tr>
    <tr><td>Workflow Automation Setup</td><td>Rp 5.000.000</td></tr>
  </table>
  <p><strong>Total Due: Rp 5.000.000</strong></p>
</body>
</html>`

	wf := workflow.Workflow{
		ID:   "wf-pdf-invoice-e2e",
		Name: "Automated Invoice Package Generator",
		Nodes: []node.Node{
			{
				ID:   "n1_trigger",
				Meta: node.Meta{Type: "timer"},
				Action: node.Action{
					Type:   "manual",
					Fields: []node.NodeField{},
				},
			},
			{
				ID:   "n2_html_invoice",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "from_html",
					HasResponse: true,
					ResponseVar: "invoice_res",
					Fields: []node.NodeField{
						{Key: "html", Value: invoiceHTML},
						{Key: "output_path", Value: invoicePDF},
						{Key: "paper_size", Value: "A4"},
					},
				},
			},
			{
				ID:   "n3_receipt_pdf",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "images_to_pdf",
					HasResponse: true,
					ResponseVar: "receipt_res",
					Fields: []node.NodeField{
						{Key: "image_paths", Value: receiptPNG},
						{Key: "output_path", Value: receiptPDF},
					},
				},
			},
			{
				ID:   "n4_merge",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "merge",
					HasResponse: true,
					ResponseVar: "merged_res",
					Fields: []node.NodeField{
						{Key: "file_paths", Value: "{{invoice_res.output_path}}, {{receipt_res.output_path}}"},
						{Key: "output_path", Value: mergedPDF},
					},
				},
			},
			{
				ID:   "n5_watermark",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "watermark",
					HasResponse: true,
					ResponseVar: "paid_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{merged_res.output_path}}"},
						{Key: "text", Value: "PAID"},
						{Key: "output_path", Value: paidPDF},
						{Key: "opacity", Value: 0.35},
						{Key: "color", Value: "#16A34A"},
					},
				},
			},
			{
				ID:   "n6_info",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "info",
					HasResponse: true,
					ResponseVar: "info_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{paid_res.output_path}}"},
					},
				},
			},
			{
				ID:   "n7_extract",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "extract_text",
					HasResponse: true,
					ResponseVar: "extracted_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{paid_res.output_path}}"},
						{Key: "pages", Value: "1"},
					},
				},
			},
			{
				ID:   "n8_verify",
				Meta: node.Meta{Type: "ifelse"},
				Action: node.Action{
					Type: "condition",
					Fields: []node.NodeField{
						{Key: "variable", Value: "{{extracted_res.text}}"},
						{Key: "operator", Value: "contains"},
						{Key: "value", Value: "INV-2026-088"},
					},
				},
			},
			{
				ID:   "n9_split_cover",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "split",
					HasResponse: true,
					ResponseVar: "cover_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{paid_res.output_path}}"},
						{Key: "mode", Value: "range"},
						{Key: "pages", Value: "1"},
						{Key: "output_path", Value: coverPDF},
					},
				},
			},
		},
		Edges: []node.Edge{
			{Source: "n1_trigger", SourceHandle: "success", Target: "n2_html_invoice"},
			{Source: "n2_html_invoice", SourceHandle: "success", Target: "n3_receipt_pdf"},
			{Source: "n3_receipt_pdf", SourceHandle: "success", Target: "n4_merge"},
			{Source: "n4_merge", SourceHandle: "success", Target: "n5_watermark"},
			{Source: "n5_watermark", SourceHandle: "success", Target: "n6_info"},
			{Source: "n6_info", SourceHandle: "success", Target: "n7_extract"},
			{Source: "n7_extract", SourceHandle: "success", Target: "n8_verify"},
			{Source: "n8_verify", SourceHandle: "true", Target: "n9_split_cover"},
		},
	}

	runner := workflow.New(nil, node.GlobalRegistry)
	vars, err := runner.RunWithResult(context.Background(), wf)
	if err != nil {
		t.Fatalf("workflow execution failed: %v", err)
	}

	// Verify info_res reports 2 pages
	infoMap, ok := vars["info_res"].(map[string]any)
	if !ok {
		t.Fatalf("expected info_res map, got %T", vars["info_res"])
	}
	if infoMap["page_count"] != 2 {
		t.Fatalf("expected merged+watermarked PDF to have 2 pages, got %v", infoMap["page_count"])
	}

	// Verify extracted_res contains invoice details
	extMap, ok := vars["extracted_res"].(map[string]any)
	if !ok {
		t.Fatalf("expected extracted_res map, got %T", vars["extracted_res"])
	}
	extText, _ := extMap["text"].(string)
	if !strings.Contains(extText, "INV-2026-088") || !strings.Contains(extText, "PT Nusantara Maju") {
		t.Fatalf("unexpected extracted text: %q", extText)
	}

	// Verify ifelse branched to true and n9_split_cover ran
	coverMap, ok := vars["cover_res"].(map[string]any)
	if !ok {
		t.Fatalf("expected cover_res map (ifelse should branch to true), got %T", vars["cover_res"])
	}
	if coverMap["output_path"] != coverPDF || coverMap["page_count"] != 1 {
		t.Fatalf("unexpected cover_res: %+v", coverMap)
	}

	// Verify Workflow Logs media capture detects output_path as renderable PDF
	rt := workflow.NewRuntimeService(nil, nil, nil, tmpDir)
	media := rt.CaptureLogMedia(wf.ID, vars["paid_res"], &node.NodeResponseType{Mime: "application/json"})
	if media == nil {
		t.Fatal("expected CaptureLogMedia to detect PDF from paid_res output_path")
	}
	if media.Kind != "pdf" || media.Mime != "application/pdf" {
		t.Fatalf("unexpected captured log media: %+v", media)
	}
}
