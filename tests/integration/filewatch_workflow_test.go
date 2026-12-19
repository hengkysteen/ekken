package integration

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"
	_ "ekken/nodes"
)

func writeSimplePDF(t *testing.T, path string, text string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 6)
	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	escaped := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(text)
	stream := fmt.Sprintf("BT /F1 18 Tf 72 720 Td (%s) Tj ET", escaped)

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [4 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents 5 0 R >>")
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))

	xrefPos := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)

	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write pdf: %v", err)
	}
}

// TestIntegration_FileWatchAutoStampInvoiceWorkflow exercises a real local automation usecase:
// Folder Watcher (on_change .pdf) -> PDF Extract Text -> If/Else ("INVOICE") -> PDF Watermark ("RECEIVED") -> PDF Info.
func TestIntegration_FileWatchAutoStampInvoiceWorkflow(t *testing.T) {
	rootDir := t.TempDir()
	inboxDir := filepath.Join(rootDir, "inbox")
	processedDir := filepath.Join(rootDir, "processed")
	if err := os.MkdirAll(inboxDir, 0o755); err != nil {
		t.Fatalf("mkdir inbox: %v", err)
	}

	wf := workflow.Workflow{
		ID:   "wf-filewatch-invoice-e2e",
		Name: "Auto-Stamp Incoming PDF Invoices",
		Nodes: []node.Node{
			{
				ID:   "n1_watch",
				Meta: node.Meta{Type: "file_watch"},
				Action: node.Action{
					Type:        "on_change",
					HasResponse: true,
					ResponseVar: "watch_res",
					Fields: []node.NodeField{
						{Key: "folder_path", Value: inboxDir},
						{Key: "events", Value: "created"},
						{Key: "extensions", Value: ".pdf"},
						{Key: "debounce_ms", Value: 100},
						{Key: "poll_interval_ms", Value: 50},
						{Key: "count", Value: 1},
					},
				},
			},
			{
				ID:   "n2_extract",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "extract_text",
					HasResponse: true,
					ResponseVar: "extracted_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{watch_res.file_path}}"},
					},
				},
			},
			{
				ID:   "n3_check",
				Meta: node.Meta{Type: "ifelse"},
				Action: node.Action{
					Type: "condition",
					Fields: []node.NodeField{
						{Key: "variable", Value: "{{extracted_res.text}}"},
						{Key: "operator", Value: "contains"},
						{Key: "value", Value: "INVOICE"},
					},
				},
			},
			{
				ID:   "n4_stamp",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "watermark",
					HasResponse: true,
					ResponseVar: "stamped_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{watch_res.file_path}}"},
						{Key: "text", Value: "RECEIVED"},
						{Key: "output_path", Value: filepath.Join(processedDir, "{{watch_res.file_name}}")},
					},
				},
			},
			{
				ID:   "n5_info",
				Meta: node.Meta{Type: "pdf"},
				Action: node.Action{
					Type:        "info",
					HasResponse: true,
					ResponseVar: "final_info",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{stamped_res.output_path}}"},
					},
				},
			},
		},
		Edges: []node.Edge{
			{Source: "n1_watch", SourceHandle: "success", Target: "n2_extract"},
			{Source: "n2_extract", SourceHandle: "success", Target: "n3_check"},
			{Source: "n3_check", SourceHandle: "true", Target: "n4_stamp"},
			{Source: "n4_stamp", SourceHandle: "success", Target: "n5_info"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	runner := workflow.New(nil, node.GlobalRegistry)

	type runOutcome struct {
		vars map[string]any
		err  error
	}
	outcomeCh := make(chan runOutcome, 1)
	go func() {
		vars, err := runner.RunWithResult(ctx, wf)
		outcomeCh <- runOutcome{vars: vars, err: err}
	}()

	// Wait for watcher to establish baseline, then drop a non-PDF (ignored) and a PDF invoice
	time.Sleep(150 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(inboxDir, "readme.txt"), []byte("ignore me"), 0o644)
	incomingPDF := filepath.Join(inboxDir, "vendor_invoice_42.pdf")
	writeSimplePDF(t, incomingPDF, "INVOICE #42 - Vendor Supplies Rp 750.000")

	var out runOutcome
	select {
	case out = <-outcomeCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for file_watch workflow to complete")
	}

	if out.err != nil {
		t.Fatalf("workflow failed: %v", out.err)
	}

	watchMap, ok := out.vars["watch_res"].(map[string]any)
	if !ok || watchMap["file_name"] != "vendor_invoice_42.pdf" || watchMap["event"] != "created" {
		t.Fatalf("unexpected watch_res: %+v", out.vars["watch_res"])
	}

	expectedStamped := filepath.Join(processedDir, "vendor_invoice_42.pdf")
	stampedMap, ok := out.vars["stamped_res"].(map[string]any)
	if !ok || stampedMap["output_path"] != expectedStamped {
		t.Fatalf("unexpected stamped_res: %+v", out.vars["stamped_res"])
	}

	if _, err := os.Stat(expectedStamped); err != nil {
		t.Fatalf("expected stamped PDF at %s: %v", expectedStamped, err)
	}

	infoMap, ok := out.vars["final_info"].(map[string]any)
	if !ok || infoMap["page_count"] != 1 {
		t.Fatalf("unexpected final_info: %+v", out.vars["final_info"])
	}
}
