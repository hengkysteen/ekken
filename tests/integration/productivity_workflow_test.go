package integration

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"
	_ "ekken/nodes"
)

// TestIntegration_ProductivityOrderPipelineWorkflow tests excel + docx together in a realistic admin workflow:
// Write Orders (.xlsx) -> Append New Order -> Create DOCX Template -> Fill Template (Mail Merge) ->
// Extract DOCX Text -> Update Row Status ("Confirmed") -> Convert to CSV (+ LogMedia CSV table capture).
func TestIntegration_ProductivityOrderPipelineWorkflow(t *testing.T) {
	dir := t.TempDir()
	ordersXLSX := filepath.Join(dir, "orders.xlsx")
	ordersCSV := filepath.Join(dir, "orders.csv")
	tplDocx := filepath.Join(dir, "order_template.docx")
	filledDocx := filepath.Join(dir, "order_ORD-002.docx")

	wf := workflow.Workflow{
		ID:   "wf-productivity-orders-e2e",
		Name: "Order Fulfillment Spreadsheet & Word Pipeline",
		Nodes: []node.Node{
			{
				ID:     "n1_trigger",
				Meta:   node.Meta{Type: "timer"},
				Action: node.Action{Type: "manual"},
			},
			{
				ID:   "n2_write_xlsx",
				Meta: node.Meta{Type: "excel"},
				Action: node.Action{
					Type:        "write",
					HasResponse: true,
					ResponseVar: "write_res",
					Fields: []node.NodeField{
						{Key: "data", Value: []map[string]any{
							{"OrderID": "ORD-001", "Customer": "Budi Santoso", "Status": "Pending"},
						}},
						{Key: "sheet", Value: "Orders"},
						{Key: "output_path", Value: ordersXLSX},
					},
				},
			},
			{
				ID:   "n3_append_xlsx",
				Meta: node.Meta{Type: "excel"},
				Action: node.Action{
					Type:        "append",
					HasResponse: true,
					ResponseVar: "append_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{write_res.output_path}}"},
						{Key: "rows", Value: map[string]any{
							"OrderID":  "ORD-002",
							"Customer": "Siti Rahma",
							"Status":   "Pending",
						}},
					},
				},
			},
			{
				ID:   "n4_create_docx_tpl",
				Meta: node.Meta{Type: "docx"},
				Action: node.Action{
					Type:        "create",
					HasResponse: true,
					ResponseVar: "tpl_res",
					Fields: []node.NodeField{
						{Key: "title", Value: "Order Confirmation"},
						{Key: "paragraphs", Value: "Dear {{customer}},\nYour order {{order_id}} is now {{status}}."},
						{Key: "output_path", Value: tplDocx},
					},
				},
			},
			{
				ID:   "n5_fill_docx",
				Meta: node.Meta{Type: "docx"},
				Action: node.Action{
					Type:        "fill_template",
					HasResponse: true,
					ResponseVar: "filled_res",
					Fields: []node.NodeField{
						{Key: "template_path", Value: "{{tpl_res.output_path}}"},
						{Key: "data", Value: map[string]any{
							"customer": "Siti Rahma",
							"order_id": "ORD-002",
							"status":   "Confirmed",
						}},
						{Key: "output_path", Value: filledDocx},
					},
				},
			},
			{
				ID:   "n6_extract_docx",
				Meta: node.Meta{Type: "docx"},
				Action: node.Action{
					Type:        "extract_text",
					HasResponse: true,
					ResponseVar: "docx_text",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{filled_res.output_path}}"},
					},
				},
			},
			{
				ID:   "n7_update_status",
				Meta: node.Meta{Type: "excel"},
				Action: node.Action{
					Type:        "update_row",
					HasResponse: true,
					ResponseVar: "update_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: ordersXLSX},
						{Key: "match_column", Value: "OrderID"},
						{Key: "match_value", Value: "ORD-002"},
						{Key: "values", Value: map[string]any{"Status": "Confirmed"}},
					},
				},
			},
			{
				ID:   "n8_convert_csv",
				Meta: node.Meta{Type: "excel"},
				Action: node.Action{
					Type:        "convert",
					HasResponse: true,
					ResponseVar: "csv_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: ordersXLSX},
						{Key: "output_path", Value: ordersCSV},
					},
				},
			},
			{
				ID:   "n9_read_csv",
				Meta: node.Meta{Type: "excel"},
				Action: node.Action{
					Type:        "read",
					HasResponse: true,
					ResponseVar: "final_rows",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{csv_res.output_path}}"},
						{Key: "has_header", Value: true},
					},
				},
			},
		},
		Edges: []node.Edge{
			{Source: "n1_trigger", SourceHandle: "success", Target: "n2_write_xlsx"},
			{Source: "n2_write_xlsx", SourceHandle: "success", Target: "n3_append_xlsx"},
			{Source: "n3_append_xlsx", SourceHandle: "success", Target: "n4_create_docx_tpl"},
			{Source: "n4_create_docx_tpl", SourceHandle: "success", Target: "n5_fill_docx"},
			{Source: "n5_fill_docx", SourceHandle: "success", Target: "n6_extract_docx"},
			{Source: "n6_extract_docx", SourceHandle: "success", Target: "n7_update_status"},
			{Source: "n7_update_status", SourceHandle: "success", Target: "n8_convert_csv"},
			{Source: "n8_convert_csv", SourceHandle: "success", Target: "n9_read_csv"},
		},
	}

	runner := workflow.New(nil, node.GlobalRegistry)
	vars, err := runner.RunWithResult(context.Background(), wf)
	if err != nil {
		t.Fatalf("order pipeline workflow failed: %v", err)
	}

	docxText, _ := vars["docx_text"].(map[string]any)["text"].(string)
	if !strings.Contains(docxText, "Siti Rahma") || !strings.Contains(docxText, "ORD-002") || !strings.Contains(docxText, "Confirmed") {
		t.Fatalf("unexpected merged docx text: %q", docxText)
	}

	finalRows := vars["final_rows"].(map[string]any)["rows"].([]map[string]any)
	if len(finalRows) != 2 || finalRows[1]["Status"] != "Confirmed" {
		t.Fatalf("expected ORD-002 status Confirmed in CSV, got %+v", finalRows)
	}

	// Verify CSV output_path triggers automatic table preview in Workflow Logs
	rt := workflow.NewRuntimeService(nil, nil, nil, dir)
	media := rt.CaptureLogMedia(wf.ID, vars["csv_res"], &node.NodeResponseType{Mime: "application/json"})
	if media == nil || media.Kind != "csv" {
		t.Fatalf("expected CaptureLogMedia kind=csv, got %+v", media)
	}
}

// TestIntegration_MarkdownAndQRCodeWorkflow tests markdown conversions + QR code generation/decoding in one workflow.
func TestIntegration_MarkdownAndQRCodeWorkflow(t *testing.T) {
	dir := t.TempDir()
	qrPath := filepath.Join(dir, "ticket_qr.png")

	wf := workflow.Workflow{
		ID:   "wf-markdown-qr-e2e",
		Name: "Event Ticket Markdown & QR Code Pipeline",
		Nodes: []node.Node{
			{
				ID:     "n1_trigger",
				Meta:   node.Meta{Type: "timer"},
				Action: node.Action{Type: "manual"},
			},
			{
				ID:   "n2_html_to_md",
				Meta: node.Meta{Type: "markdown"},
				Action: node.Action{
					Type:        "html_to_markdown",
					HasResponse: true,
					ResponseVar: "md_body",
					Fields: []node.NodeField{
						{Key: "html", Value: "<h1>Ekken Summit 2026</h1><p>Ticket ID: <strong>TICKET-2026-99</strong></p>"},
					},
				},
			},
			{
				ID:   "n3_md_to_html",
				Meta: node.Meta{Type: "markdown"},
				Action: node.Action{
					Type:        "markdown_to_html",
					HasResponse: true,
					ResponseVar: "styled_html",
					Fields: []node.NodeField{
						{Key: "markdown", Value: "{{md_body}}"},
						{Key: "wrap_document", Value: true},
						{Key: "title", Value: "Event Ticket"},
					},
				},
			},
			{
				ID:   "n4_html_to_text",
				Meta: node.Meta{Type: "markdown"},
				Action: node.Action{
					Type:        "html_to_text",
					HasResponse: true,
					ResponseVar: "plain_summary",
					Fields: []node.NodeField{
						{Key: "html", Value: "{{styled_html}}"},
					},
				},
			},
			{
				ID:   "n5_gen_qr",
				Meta: node.Meta{Type: "qrcode"},
				Action: node.Action{
					Type:        "generate",
					HasResponse: true,
					ResponseVar: "qr_res",
					Fields: []node.NodeField{
						{Key: "mode", Value: "text"},
						{Key: "content", Value: "TICKET-2026-99"},
						{Key: "size", Value: 256},
						{Key: "output_path", Value: qrPath},
					},
				},
			},
			{
				ID:   "n6_decode_qr",
				Meta: node.Meta{Type: "qrcode"},
				Action: node.Action{
					Type:        "decode",
					HasResponse: true,
					ResponseVar: "decoded_qr",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{qr_res.output_path}}"},
					},
				},
			},
			{
				ID:   "n7_verify",
				Meta: node.Meta{Type: "ifelse"},
				Action: node.Action{
					Type: "condition",
					Fields: []node.NodeField{
						{Key: "variable", Value: "{{decoded_qr.text}}"},
						{Key: "operator", Value: "contains"},
						{Key: "value", Value: "TICKET-2026-99"},
					},
				},
			},
		},
		Edges: []node.Edge{
			{Source: "n1_trigger", SourceHandle: "success", Target: "n2_html_to_md"},
			{Source: "n2_html_to_md", SourceHandle: "success", Target: "n3_md_to_html"},
			{Source: "n3_md_to_html", SourceHandle: "success", Target: "n4_html_to_text"},
			{Source: "n4_html_to_text", SourceHandle: "success", Target: "n5_gen_qr"},
			{Source: "n5_gen_qr", SourceHandle: "success", Target: "n6_decode_qr"},
			{Source: "n6_decode_qr", SourceHandle: "success", Target: "n7_verify"},
		},
	}

	runner := workflow.New(nil, node.GlobalRegistry)
	vars, err := runner.RunWithResult(context.Background(), wf)
	if err != nil {
		t.Fatalf("markdown+qrcode workflow failed: %v", err)
	}

	plain, _ := vars["plain_summary"].(string)
	if !strings.Contains(plain, "Ekken Summit 2026") || !strings.Contains(plain, "TICKET-2026-99") {
		t.Fatalf("unexpected plain summary: %q", plain)
	}

	decodedText, _ := vars["decoded_qr"].(map[string]any)["text"].(string)
	if decodedText != "TICKET-2026-99" {
		t.Fatalf("unexpected decoded QR: %q", decodedText)
	}

	// Verify QR PNG output_path triggers automatic image preview in Workflow Logs
	rt := workflow.NewRuntimeService(nil, nil, nil, dir)
	media := rt.CaptureLogMedia(wf.ID, vars["qr_res"], &node.NodeResponseType{Mime: "application/json"})
	if media == nil || media.Kind != "image" || media.Mime != "image/png" {
		t.Fatalf("expected CaptureLogMedia kind=image/png, got %+v", media)
	}
}
