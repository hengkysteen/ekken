package excelnode

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ekken/internal/features/workflow/node"

	"github.com/xuri/excelize/v2"
)

func isCSVPath(path string) bool {
	return strings.EqualFold(filepath.Ext(strings.TrimSpace(path)), ".csv")
}

func readAllRows(filePath, sheetName string) ([][]string, string, error) {
	if isCSVPath(filePath) {
		f, err := os.Open(filePath)
		if err != nil {
			return nil, "", fmt.Errorf("failed to open csv '%s': %w", filePath, err)
		}
		defer f.Close()
		r := csv.NewReader(f)
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			return nil, "", fmt.Errorf("failed to parse csv '%s': %w", filePath, err)
		}
		return rows, "", nil
	}

	xf, err := excelize.OpenFile(filePath)
	if err != nil {
		return nil, "", fmt.Errorf("failed to open xlsx '%s': %w", filePath, err)
	}
	defer xf.Close()

	sheet := resolveSheetName(xf, sheetName)
	if sheet == "" {
		return nil, "", fmt.Errorf("workbook has no sheets")
	}
	rows, err := xf.GetRows(sheet)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read sheet '%s': %w", sheet, err)
	}
	return rows, sheet, nil
}

func resolveSheetName(xf *excelize.File, requested string) string {
	if strings.TrimSpace(requested) != "" {
		return strings.TrimSpace(requested)
	}
	sheets := xf.GetSheetList()
	if len(sheets) == 0 {
		return ""
	}
	return sheets[0]
}

func writeAllRows(outPath, sheetName string, rows [][]string) error {
	if err := ensureParentDir(outPath); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	if isCSVPath(outPath) {
		f, err := os.Create(outPath)
		if err != nil {
			return fmt.Errorf("failed to create csv '%s': %w", outPath, err)
		}
		defer f.Close()
		w := csv.NewWriter(f)
		if err := w.WriteAll(rows); err != nil {
			return fmt.Errorf("failed to write csv: %w", err)
		}
		w.Flush()
		return w.Error()
	}

	xf := excelize.NewFile()
	defer xf.Close()

	sheet := strings.TrimSpace(sheetName)
	if sheet == "" {
		sheet = "Sheet1"
	}
	defaultSheet := xf.GetSheetName(0)
	if defaultSheet != sheet {
		_ = xf.SetSheetName(defaultSheet, sheet)
	}

	for rIdx, row := range rows {
		for cIdx, val := range row {
			cell, err := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			if err != nil {
				return err
			}
			if err := xf.SetCellValue(sheet, cell, val); err != nil {
				return err
			}
		}
	}
	if err := xf.SaveAs(outPath); err != nil {
		return fmt.Errorf("failed to save xlsx '%s': %w", outPath, err)
	}
	return nil
}

func (n *ExcelNode) executeRead(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	sheetName := getStringField(n.Action, "sheet", ctx.Variables)
	cellRange := getStringField(n.Action, "range", ctx.Variables)
	hasHeader := getBoolField(n.Action, "has_header", true)
	limit := int(getFloatField(n.Action, "limit", 0))

	rows, resolvedSheet, err := readAllRows(filePath, sheetName)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	if cellRange != "" {
		rows, err = sliceByRange(rows, cellRange)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
	}

	if hasHeader {
		if len(rows) == 0 {
			return jsonResult(map[string]any{
				"file_path": filePath,
				"sheet":     resolvedSheet,
				"headers":   []string{},
				"rows":      []map[string]any{},
				"row_count": 0,
			}), nil
		}
		headers := rows[0]
		dataRows := rows[1:]
		if limit > 0 && len(dataRows) > limit {
			dataRows = dataRows[:limit]
		}
		objects := make([]map[string]any, 0, len(dataRows))
		for _, r := range dataRows {
			obj := make(map[string]any, len(headers))
			for i, h := range headers {
				key := strings.TrimSpace(h)
				if key == "" {
					key = fmt.Sprintf("col_%d", i+1)
				}
				val := ""
				if i < len(r) {
					val = r[i]
				}
				obj[key] = val
			}
			objects = append(objects, obj)
		}
		return jsonResult(map[string]any{
			"file_path": filePath,
			"sheet":     resolvedSheet,
			"headers":   headers,
			"rows":      objects,
			"row_count": len(objects),
		}), nil
	}

	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return jsonResult(map[string]any{
		"file_path": filePath,
		"sheet":     resolvedSheet,
		"rows":      rows,
		"row_count": len(rows),
	}), nil
}

func (n *ExcelNode) executeWrite(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}
	sheetName := getStringField(n.Action, "sheet", ctx.Variables)
	if sheetName == "" {
		sheetName = "Sheet1"
	}

	rows, err := parseRowsPayload(n.Action, "data", ctx.Variables, nil)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	if err := writeAllRows(outPath, sheetName, rows); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	mime := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	if isCSVPath(outPath) {
		mime = "text/csv; charset=utf-8"
	}
	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   mime,
		"sheet":       sheetName,
		"row_count":   len(rows),
	}), nil
}

func (n *ExcelNode) executeAppend(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	sheetName := getStringField(n.Action, "sheet", ctx.Variables)

	existingRows, resolvedSheet, err := readAllRows(filePath, sheetName)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	var existingHeaders []string
	if len(existingRows) > 0 {
		existingHeaders = existingRows[0]
	}

	newRows, err := parseRowsPayload(n.Action, "rows", ctx.Variables, existingHeaders)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	if isCSVPath(filePath) {
		combined := append(existingRows, newRows...)
		if err := writeAllRows(filePath, "", combined); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(map[string]any{
			"output_path": filePath,
			"mime_type":   "text/csv; charset=utf-8",
			"appended":    len(newRows),
			"total_rows":  len(combined),
		}), nil
	}

	xf, err := excelize.OpenFile(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open xlsx '%s': %w", filePath, err)
	}
	defer xf.Close()

	startRow := len(existingRows) + 1
	for i, row := range newRows {
		for cIdx, val := range row {
			cell, err := excelize.CoordinatesToCellName(cIdx+1, startRow+i)
			if err != nil {
				return node.NodeExecutionResult{Handle: "error"}, err
			}
			if err := xf.SetCellValue(resolvedSheet, cell, val); err != nil {
				return node.NodeExecutionResult{Handle: "error"}, err
			}
		}
	}
	if err := xf.Save(); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to save xlsx: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path": filePath,
		"mime_type":   "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"sheet":       resolvedSheet,
		"appended":    len(newRows),
		"total_rows":  len(existingRows) + len(newRows),
	}), nil
}

func (n *ExcelNode) executeUpdateRow(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	sheetName := getStringField(n.Action, "sheet", ctx.Variables)
	rowNumber := int(getFloatField(n.Action, "row_number", 0))
	matchCol := getStringField(n.Action, "match_column", ctx.Variables)
	matchVal := getStringField(n.Action, "match_value", ctx.Variables)

	if rowNumber <= 0 && matchCol == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("either row_number (> 0) or match_column is required")
	}

	updates, err := parseUpdateMap(n.Action, "values", ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	if len(updates) == 0 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("values must contain at least one column to update")
	}

	rows, resolvedSheet, err := readAllRows(filePath, sheetName)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	if len(rows) == 0 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("spreadsheet is empty")
	}

	headers := rows[0]
	headerIdx := make(map[string]int, len(headers))
	for i, h := range headers {
		headerIdx[strings.TrimSpace(h)] = i
	}

	// Find target 0-based row indices
	var targetRows []int
	if rowNumber > 0 {
		if rowNumber > len(rows) {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("row_number %d exceeds total rows (%d)", rowNumber, len(rows))
		}
		targetRows = append(targetRows, rowNumber-1)
	} else {
		colIdx, ok := headerIdx[matchCol]
		if !ok {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("match_column '%s' not found in headers", matchCol)
		}
		for i := 1; i < len(rows); i++ {
			if colIdx < len(rows[i]) && strings.TrimSpace(rows[i][colIdx]) == matchVal {
				targetRows = append(targetRows, i)
			}
		}
	}

	if len(targetRows) == 0 {
		return jsonResult(map[string]any{
			"output_path":  filePath,
			"updated_rows": 0,
		}), nil
	}

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	// Ensure any new header keys exist if updating by column name
	for colName := range updates {
		if _, ok := headerIdx[colName]; !ok {
			headerIdx[colName] = len(headers)
			headers = append(headers, colName)
			rows[0] = headers
		}
	}

	if isCSVPath(filePath) {
		for _, rIdx := range targetRows {
			for len(rows[rIdx]) < len(headers) {
				rows[rIdx] = append(rows[rIdx], "")
			}
			for colName, val := range updates {
				rows[rIdx][headerIdx[colName]] = val
			}
		}
		if err := writeAllRows(filePath, "", rows); err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(map[string]any{
			"output_path":  filePath,
			"mime_type":    "text/csv; charset=utf-8",
			"updated_rows": len(targetRows),
		}), nil
	}

	xf, err := excelize.OpenFile(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open xlsx '%s': %w", filePath, err)
	}
	defer xf.Close()

	// Write any newly added headers
	for cIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(cIdx+1, 1)
		_ = xf.SetCellValue(resolvedSheet, cell, h)
	}
	for _, rIdx := range targetRows {
		for colName, val := range updates {
			cIdx := headerIdx[colName]
			cell, err := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			if err != nil {
				return node.NodeExecutionResult{Handle: "error"}, err
			}
			if err := xf.SetCellValue(resolvedSheet, cell, val); err != nil {
				return node.NodeExecutionResult{Handle: "error"}, err
			}
		}
	}
	if err := xf.Save(); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to save xlsx: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path":  filePath,
		"mime_type":    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"sheet":        resolvedSheet,
		"updated_rows": len(targetRows),
	}), nil
}

func (n *ExcelNode) executeSetCell(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	cell := strings.ToUpper(getStringField(n.Action, "cell", ctx.Variables))
	value := getStringField(n.Action, "value", ctx.Variables)
	sheetName := getStringField(n.Action, "sheet", ctx.Variables)

	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if cell == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("cell coordinate is required")
	}

	xf, err := excelize.OpenFile(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open xlsx '%s': %w", filePath, err)
	}
	defer xf.Close()

	sheet := resolveSheetName(xf, sheetName)
	if err := xf.SetCellValue(sheet, cell, value); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to set cell '%s': %w", cell, err)
	}
	if err := xf.Save(); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to save xlsx: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path": filePath,
		"sheet":       sheet,
		"cell":        cell,
		"value":       value,
	}), nil
}

func (n *ExcelNode) executeListSheets(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	xf, err := excelize.OpenFile(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open xlsx '%s': %w", filePath, err)
	}
	defer xf.Close()

	sheets := xf.GetSheetList()
	return jsonResult(map[string]any{
		"file_path":   filePath,
		"sheets":      sheets,
		"sheet_count": len(sheets),
	}), nil
}

func (n *ExcelNode) executeConvert(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	sheetName := getStringField(n.Action, "sheet", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	rows, resolvedSheet, err := readAllRows(filePath, sheetName)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	targetSheet := sheetName
	if targetSheet == "" {
		targetSheet = resolvedSheet
	}
	if targetSheet == "" {
		targetSheet = "Sheet1"
	}
	if err := writeAllRows(outPath, targetSheet, rows); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	mime := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	if isCSVPath(outPath) {
		mime = "text/csv; charset=utf-8"
	}
	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   mime,
		"row_count":   len(rows),
	}), nil
}

func sliceByRange(rows [][]string, cellRange string) ([][]string, error) {
	parts := strings.Split(strings.TrimSpace(cellRange), ":")
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid range '%s' (expected format like A1:D50)", cellRange)
	}
	c1, r1, err := excelize.CellNameToCoordinates(strings.TrimSpace(parts[0]))
	if err != nil {
		return nil, fmt.Errorf("invalid range start '%s': %w", parts[0], err)
	}
	c2, r2, err := excelize.CellNameToCoordinates(strings.TrimSpace(parts[1]))
	if err != nil {
		return nil, fmt.Errorf("invalid range end '%s': %w", parts[1], err)
	}
	if c1 > c2 {
		c1, c2 = c2, c1
	}
	if r1 > r2 {
		r1, r2 = r2, r1
	}

	var sliced [][]string
	for r := r1 - 1; r < r2 && r < len(rows); r++ {
		srcRow := rows[r]
		row := make([]string, 0, c2-c1+1)
		for c := c1 - 1; c < c2; c++ {
			if c < len(srcRow) {
				row = append(row, srcRow[c])
			} else {
				row = append(row, "")
			}
		}
		sliced = append(sliced, row)
	}
	return sliced, nil
}

// parseRowsPayload parses a JSON object, array of objects, or 2D array into [][]string.
// If existingHeaders is provided (append mode), object rows align to existingHeaders without emitting a header row.
func parseRowsPayload(action node.Action, key string, vars map[string]any, existingHeaders []string) ([][]string, error) {
	val := node.FieldValue(action, key)
	if val == nil {
		return nil, fmt.Errorf("%s is required", key)
	}

	var decoded any
	switch v := val.(type) {
	case string:
		resolved := strings.TrimSpace(node.ParseTemplate(v, vars))
		if resolved == "" {
			return nil, fmt.Errorf("%s is required", key)
		}
		if err := json.Unmarshal([]byte(resolved), &decoded); err != nil {
			return nil, fmt.Errorf("invalid %s JSON: %w", key, err)
		}
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("invalid %s format: %w", key, err)
		}
		if err := json.Unmarshal(b, &decoded); err != nil {
			return nil, fmt.Errorf("invalid %s format: %w", key, err)
		}
	}

	// Normalize single object into slice of objects
	if obj, ok := decoded.(map[string]any); ok {
		decoded = []any{obj}
	}

	arr, ok := decoded.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a JSON array or object", key)
	}
	if len(arr) == 0 {
		return [][]string{}, nil
	}

	// Case 1: Array of objects
	if _, isObj := arr[0].(map[string]any); isObj {
		headers := existingHeaders
		includeHeaderRow := false
		if len(headers) == 0 {
			headerSet := make(map[string]bool)
			for _, item := range arr {
				if m, ok := item.(map[string]any); ok {
					for k := range m {
						headerSet[k] = true
					}
				}
			}
			headers = make([]string, 0, len(headerSet))
			for k := range headerSet {
				headers = append(headers, k)
			}
			sort.Strings(headers)
			includeHeaderRow = true
		}

		out := make([][]string, 0, len(arr)+1)
		if includeHeaderRow {
			out = append(out, headers)
		}
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			row := make([]string, len(headers))
			for i, h := range headers {
				if v, exists := m[h]; exists && v != nil {
					row[i] = fmt.Sprintf("%v", v)
				}
			}
			out = append(out, row)
		}
		return out, nil
	}

	// Case 2: 2D array (or 1D array of primitives treated as a single row)
	if _, isRow := arr[0].([]any); isRow {
		out := make([][]string, 0, len(arr))
		for _, item := range arr {
			sub, ok := item.([]any)
			if !ok {
				continue
			}
			row := make([]string, len(sub))
			for i, cell := range sub {
				if cell != nil {
					row[i] = fmt.Sprintf("%v", cell)
				}
			}
			out = append(out, row)
		}
		return out, nil
	}

	row := make([]string, len(arr))
	for i, cell := range arr {
		if cell != nil {
			row[i] = fmt.Sprintf("%v", cell)
		}
	}
	return [][]string{row}, nil
}

func parseUpdateMap(action node.Action, key string, vars map[string]any) (map[string]string, error) {
	val := node.FieldValue(action, key)
	rawMap := make(map[string]any)
	switch v := val.(type) {
	case map[string]any:
		rawMap = v
	case string:
		resolved := strings.TrimSpace(node.ParseTemplate(v, vars))
		if resolved == "" {
			return map[string]string{}, nil
		}
		if err := json.Unmarshal([]byte(resolved), &rawMap); err != nil {
			return nil, fmt.Errorf("invalid %s JSON object: %w", key, err)
		}
	default:
		b, err := json.Marshal(val)
		if err != nil || json.Unmarshal(b, &rawMap) != nil {
			return nil, fmt.Errorf("invalid %s format", key)
		}
	}

	out := make(map[string]string, len(rawMap))
	for k, v := range rawMap {
		if s, ok := v.(string); ok {
			out[k] = node.ParseTemplate(s, vars)
		} else {
			out[k] = fmt.Sprintf("%v", v)
		}
	}
	return out, nil
}
