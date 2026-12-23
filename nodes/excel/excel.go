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
				Icon:        "https://www.svgrepo.com/show/192126/excel.svg",
				Tags:        []string{"Documents"},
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
						{Key: "file_path", Type: "string", Required: true, Label: "Spreadsheet File"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name"},
						{Key: "range", Type: "string", Default: "", Label: "Cell Range"},
						{Key: "has_header", Type: "boolean", Default: true, Label: "First Row as Headers"},
						{Key: "limit", Type: "number", Default: 0, Label: "Max Rows"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx or data.csv",
								"helper":             "Supports .xlsx and .csv files",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "Sheet1",
								"helper":      "Optional (.xlsx only). Defaults to the first sheet.",
							}},
							{Key: "range", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "e.g. A1:D50",
								"helper":      "Optional cell range, e.g. A1:D50",
							}},
							{Key: "limit", Component: "number", Flex: 8, Options: map[string]any{
								"min":    0,
								"step":   10,
								"helper": "0 = read all rows",
							}},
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
						{Key: "data", Type: "json", Required: true, Label: "Rows Data", Default: "[]"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output File"},
						{Key: "sheet", Type: "string", Default: "Sheet1", Label: "Sheet Name"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "data", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "150px",
								"helper": "JSON array of objects [{\"Name\":\"Budi\",\"Status\":\"Pending\"}] or 2D array",
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":                        "/tmp/report.xlsx or /tmp/report.csv",
								"helper":                             "Supports .xlsx or .csv output",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "report.xlsx",
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "Sheet1",
								"helper":      "Sheet name for .xlsx output (default: Sheet1)",
							}},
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
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name"},
						{Key: "rows", Type: "json", Required: true, Label: "Rows to Append", Default: "{}"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "Sheet1",
								"helper":      "Optional (.xlsx only). Defaults to the first sheet.",
							}},
						},
						{
							{Key: "rows", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "140px",
								"helper": "JSON single object {...}, array of objects [{...}], or 2D array [[...]]",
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
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name"},
						{Key: "row_number", Type: "number", Default: 0, Label: "Row Number"},
						{Key: "match_column", Type: "string", Default: "", Label: "Match Column"},
						{Key: "match_value", Type: "string", Default: "", Label: "Match Value"},
						{Key: "values", Type: "json", Required: true, Label: "Values to Update", Default: "{}"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "Sheet1",
								"helper":      "Optional (.xlsx only). Defaults to the first sheet.",
							}},
						},
						{
							{Key: "row_number", Component: "number", Flex: 8, Options: map[string]any{
								"min":    0,
								"helper": "Optional 1-based row number (> 0 to update exact row)",
							}},
							{Key: "match_column", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "e.g. Email or ID",
								"helper":      "Column header to match when Row Number is 0",
							}},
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
						{Key: "file_path", Type: "string", Required: true, Label: "Spreadsheet File"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name"},
						{Key: "cell", Type: "string", Required: true, Label: "Cell Coordinate"},
						{Key: "value", Type: "string", Required: true, Label: "Cell Value"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/data.xlsx",
								"helper":             "Target .xlsx workbook file",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "Sheet1",
								"helper":      "Optional. Defaults to the first sheet.",
							}},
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
						{Key: "file_path", Type: "string", Required: true, Label: "Spreadsheet File"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/workbook.xlsx",
								"helper":             "Target .xlsx workbook file",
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
						{Key: "file_path", Type: "string", Required: true, Label: "Source File"},
						{Key: "sheet", Type: "string", Default: "", Label: "Sheet Name"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output File"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 16, Options: map[string]any{
								"placeholder":        "/path/to/source.xlsx",
								"helper":             "Input .xlsx or .csv file",
								"native_file_picker": true,
							}},
							{Key: "sheet", Component: "input", Flex: 8, Options: map[string]any{
								"placeholder": "Sheet1",
								"helper":      "Optional (.xlsx only). Defaults to the first sheet.",
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/output.csv",
								"helper":                             "Target .csv or .xlsx file",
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
