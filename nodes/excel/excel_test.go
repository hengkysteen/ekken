package excelnode

import (
	"context"
	"path/filepath"
	"testing"

	"ekken/internal/features/workflow/node"
)

func newTestCtx() *node.NodeContext {
	ctx := context.Background()
	return &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
	}
}

func TestExcelAllActions(t *testing.T) {
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "contacts.xlsx")
	csvPath := filepath.Join(dir, "contacts.csv")

	// 1. Write .xlsx
	writeRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type": "write",
		"data": []map[string]any{
			{"Email": "budi@example.com", "Name": "Budi", "Status": "Pending"},
			{"Email": "siti@example.com", "Name": "Siti", "Status": "Pending"},
		},
		"sheet":       "Leads",
		"output_path": xlsxPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("write xlsx failed: %v", err)
	}
	if writeRes.Response.(map[string]any)["row_count"] != 3 { // 1 header + 2 data rows
		t.Fatalf("unexpected write response: %+v", writeRes.Response)
	}

	// 2. List sheets
	listRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":      "list_sheets",
		"file_path": xlsxPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("list_sheets failed: %v", err)
	}
	sheets := listRes.Response.(map[string]any)["sheets"].([]string)
	if len(sheets) != 1 || sheets[0] != "Leads" {
		t.Fatalf("expected [Leads], got %v", sheets)
	}

	// 3. Append row
	appRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":      "append",
		"file_path": xlsxPath,
		"rows":      map[string]any{"Email": "andi@example.com", "Name": "Andi", "Status": "Pending"},
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if appRes.Response.(map[string]any)["total_rows"] != 4 {
		t.Fatalf("unexpected append response: %+v", appRes.Response)
	}

	// 4. Update row by match_column
	updRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":         "update_row",
		"file_path":    xlsxPath,
		"match_column": "Email",
		"match_value":  "siti@example.com",
		"values":       map[string]any{"Status": "Sent"},
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("update_row failed: %v", err)
	}
	if updRes.Response.(map[string]any)["updated_rows"] != 1 {
		t.Fatalf("unexpected update_row response: %+v", updRes.Response)
	}

	// 5. Set cell directly (B2 = "Budi Updated")
	_, err = (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":      "set_cell",
		"file_path": xlsxPath,
		"cell":      "B2",
		"value":     "Budi Updated",
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("set_cell failed: %v", err)
	}

	// 6. Read with range and limit
	readRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":       "read",
		"file_path":  xlsxPath,
		"range":      "A1:C4",
		"has_header": true,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	rows := readRes.Response.(map[string]any)["rows"].([]map[string]any)
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0]["Name"] != "Budi Updated" || rows[1]["Status"] != "Sent" || rows[2]["Name"] != "Andi" {
		t.Fatalf("unexpected rows content: %+v", rows)
	}

	// 7. Convert .xlsx -> .csv
	convRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":        "convert",
		"file_path":   xlsxPath,
		"output_path": csvPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("convert xlsx->csv failed: %v", err)
	}
	cm := convRes.Response.(map[string]any)
	if cm["output_path"] != csvPath || cm["mime_type"] != "text/csv; charset=utf-8" {
		t.Fatalf("unexpected convert response: %+v", cm)
	}

	// 8. Read back the generated .csv
	csvReadRes, err := (&ExcelNode{Action: node.ActionFromMap(map[string]any{
		"type":       "read",
		"file_path":  csvPath,
		"has_header": true,
		"limit":      2,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("read csv failed: %v", err)
	}
	if csvReadRes.Response.(map[string]any)["row_count"] != 2 {
		t.Fatalf("expected limit=2 rows, got %+v", csvReadRes.Response)
	}
}

func TestExcelStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := &ExcelNode{Action: node.ActionFromMap(map[string]any{"type": "read"})}
	if _, err := n.Execute(&node.NodeContext{Stop: ctx.Done(), Context: ctx}); err != node.ErrNodeStopped {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}
}
