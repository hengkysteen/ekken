package excelnode

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"
)

type ExcelNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "excel",
				Label:       "Excel / CSV",
				Icon:        "https://api.iconify.design/mdi/file-excel-box.svg",
				Tags:        []string{"System", "Documents"},
				Description: "Read, write, append, update rows/cells, list sheets, and convert between .xlsx and .csv.",
			},
			DefaultAction: "read",
			Actions: []node.Action{
				{
					Type:         "read",
					Label:        "Read Spreadsheet",
					Description:  "Read .xlsx or .csv into array of objects or raw rows",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Spreadsheet File (.xlsx / .csv)"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name (optional, .xlsx)"},
						{Key: "range", Type: "string", Default: "", Label: "Cell Range (optional, e.g. A1:D50)"},
						{Key: "has_header", Type: "boolean", Default: true, Label: "First Row as Headers"},
						{Key: "limit", Type: "number", Default: 0, Label: "Max Rows (0 = all)"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx or data.csv",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "Sheet1 (default: first sheet)"}},
							{Key: "range", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "e.g. A1:D50"}},
							{Key: "limit", Component: "number", Flex: 8, Options: map[string]any{"min": 0, "step": 10}},
						},
						{
							{Key: "has_header", Component: "switch", Flex: 24},
						},
					},
				},
				{
					Type:         "write",
					Label:        "Write Spreadsheet",
					Description:  "Write JSON array data into a new .xlsx or .csv file",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "data", Type: "json", Required: true, Label: "Rows Data (JSON)", Default: "[]"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output File (.xlsx / .csv)"},
						{Key: "sheet", Type: "string", Default: "Sheet1", Label: "Sheet Name (.xlsx)"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "data", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "150px",
								"helper": "Array of objects [{\"Name\":\"Budi\",\"Status\":\"Pending\"}] or 2D array",
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":                        "/tmp/report.xlsx or /tmp/report.csv",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "report.xlsx",
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "Sheet1"}},
						},
					},
				},
				{
					Type:         "append",
					Label:        "Append Rows",
					Description:  "Append one or more rows to an existing .xlsx or .csv without overwriting",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Spreadsheet File"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name (optional, .xlsx)"},
						{Key: "rows", Type: "json", Required: true, Label: "Row(s) to Append (JSON)", Default: "{}"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "Default: first sheet"}},
						},
						{
							{Key: "rows", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "140px",
								"helper": "Single object {...}, array of objects [{...}], or 2D array [[...]]",
							}},
						},
					},
				},
				{
					Type:         "update_row",
					Label:        "Update Row",
					Description:  "Update columns in a specific row (by row number or column match)",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Spreadsheet File"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name (optional, .xlsx)"},
						{Key: "row_number", Type: "number", Default: 0, Label: "Row Number (1-based, optional)"},
						{Key: "match_column", Type: "string", Default: "", Label: "Or Match Column Header"},
						{Key: "match_value", Type: "string", Default: "", Label: "Match Value"},
						{Key: "values", Type: "json", Required: true, Label: "Values to Update (JSON)", Default: "{}"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "Default: first sheet"}},
						},
						{
							{Key: "row_number", Component: "number", Flex: 8, Options: map[string]any{"min": 0, "helper": "Set > 0 to update exact row"}},
							{Key: "match_column", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "e.g. Email or ID"}},
							{Key: "match_value", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "e.g. budi@example.com"}},
						},
						{
							{Key: "values", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "120px",
								"helper": "JSON object of column header -> new value, e.g. {\"Status\": \"Sent\"}",
							}},
						},
					},
				},
				{
					Type:         "set_cell",
					Label:        "Set Cell",
					Description:  "Update a single cell by coordinate (e.g. C2) in an .xlsx file",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Excel File (.xlsx)"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name (optional)"},
						{Key: "cell", Type: "string", Required: true, Label: "Cell Coordinate"},
						{Key: "value", Type: "string", Required: true, Label: "Cell Value"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "Default: first sheet"}},
						},
						{
							{Key: "cell", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "e.g. C2"}},
							{Key: "value", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "e.g. Sent"}},
						},
					},
				},
				{
					Type:         "list_sheets",
					Label:        "List Sheets",
					Description:  "Return all sheet names in an .xlsx workbook",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Excel File (.xlsx)"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/workbook.xlsx",
								"native_file_picker": true,
							}},
						},
					},
				},
				{
					Type:         "convert",
					Label:        "Convert (.xlsx ↔ .csv)",
					Description:  "Convert between Excel (.xlsx) and CSV (.csv) files",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "Source File (.xlsx or .csv)"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name (optional)"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output File (.csv or .xlsx)"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/source.xlsx",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{"placeholder": "Sheet1"}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/output.csv",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "output.csv",
							}},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &ExcelNode{Action: action}
		},
	})
}

func (n *ExcelNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	switch n.Action.Type {
	case "read":
		return n.executeRead(ctx)
	case "write":
		return n.executeWrite(ctx)
	case "append":
		return n.executeAppend(ctx)
	case "update_row":
		return n.executeUpdateRow(ctx)
	case "set_cell":
		return n.executeSetCell(ctx)
	case "list_sheets":
		return n.executeListSheets(ctx)
	case "convert":
		return n.executeConvert(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown excel action: %s", n.Action.Type)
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
