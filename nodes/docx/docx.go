package docxnode

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"ekken/internal/features/workflow/node"
)

type DocxNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "docx",
				Label:       "Word (DOCX)",
				Icon:        "https://www.svgrepo.com/show/192125/word.svg",
				Tags:        []string{"Documents"},
				Description: "Extract text, fill mail-merge templates, and create Word (.docx) documents.",
			},
			DefaultAction: "extract_text",
			Actions: []node.Action{
				{
					Type:         "extract_text",
					Label:        "Extract Text",
					Description:  "Extract paragraphs and table content from a .docx file",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "file_path", Type: "string", Required: true, Label: "DOCX File"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "file_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/document.docx",
								"native_file_picker": true,
							}},
						},
					},
				},
				{
					Type:         "fill_template",
					Label:        "Fill Template",
					Description:  "Replace {{key}} placeholders in a .docx template and save to a new file",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "template_path", Type: "string", Required: true, Label: "Template DOCX"},
						{Key: "data", Type: "json", Required: true, Label: "Template Data", Default: "{}"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output DOCX Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "template_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/path/to/template.docx",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "data", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "140px",
								"helper": "JSON object mapping placeholder names to replacement text, e.g. {\"name\": \"Budi\"}",
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/filled.docx",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "filled.docx",
							}},
						},
					},
				},
				{
					Type:         "create",
					Label:        "Create Document",
					Description:  "Generate a new .docx document from title, paragraphs, and optional tables",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "title", Type: "string", Default: "", Label: "Title"},
						{Key: "paragraphs", Type: "string", Default: "", Label: "Paragraphs"},
						{Key: "tables", Type: "json", Default: "[]", Label: "Tables"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output DOCX Path"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "title", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder": "Monthly Sales Report",
								"helper":      "Optional document title heading",
							}},
						},
						{
							{Key: "paragraphs", Component: "textarea", Flex: 24, Options: map[string]any{
								"rows":        5,
								"placeholder": "Line 1 paragraph\nLine 2 paragraph (or JSON array of strings)",
							}},
						},
						{
							{Key: "tables", Component: "jsonEditor", Flex: 24, Options: map[string]any{
								"height": "120px",
								"helper": "Optional JSON 2D array [[\"Item\",\"Qty\"],[\"Book\",\"2\"]] or array of tables",
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                        "/tmp/report.docx",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "report.docx",
							}},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &DocxNode{Action: action}
		},
	})
}

func (n *DocxNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	switch n.Action.Type {
	case "extract_text":
		return n.executeExtractText(ctx)
	case "fill_template":
		return n.executeFillTemplate(ctx)
	case "create":
		return n.executeCreate(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown docx action: %s", n.Action.Type)
	}
}

func (n *DocxNode) executeExtractText(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}

	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open docx '%s': %w", filePath, err)
	}
	defer zr.Close()

	var docBytes []byte
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to read word/document.xml: %w", err)
			}
			docBytes, err = io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to read word/document.xml: %w", err)
			}
			break
		}
	}
	if len(docBytes) == 0 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("invalid docx: word/document.xml not found")
	}

	paragraphs, tables, combined, err := parseDocumentXML(docBytes)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to parse docx XML: %w", err)
	}

	return jsonResult(map[string]any{
		"file_path":       filePath,
		"text":            combined,
		"paragraphs":      paragraphs,
		"tables":          tables,
		"paragraph_count": len(paragraphs),
		"table_count":     len(tables),
	}), nil
}

func (n *DocxNode) executeFillTemplate(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	templatePath := getStringField(n.Action, "template_path", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if templatePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("template_path is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	dataMap, err := parseDataMap(n.Action, "data", ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	zr, err := zip.OpenReader(templatePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open template '%s': %w", templatePath, err)
	}
	defer zr.Close()

	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	outFile, err := os.Create(outPath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output docx '%s': %w", outPath, err)
	}
	defer outFile.Close()

	zw := zip.NewWriter(outFile)
	replacements := 0

	for _, f := range zr.File {
		if isStopped(ctx) {
			zw.Close()
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}

		rc, err := f.Open()
		if err != nil {
			zw.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to read entry '%s': %w", f.Name, err)
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			zw.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to read entry '%s': %w", f.Name, err)
		}

		if isWordTextPart(f.Name) {
			updated, count := replaceDocxPlaceholders(string(content), dataMap)
			content = []byte(updated)
			replacements += count
		}

		w, err := zw.Create(f.Name)
		if err != nil {
			zw.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to write entry '%s': %w", f.Name, err)
		}
		if _, err := w.Write(content); err != nil {
			zw.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to write entry '%s': %w", f.Name, err)
		}
	}

	if err := zw.Close(); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to finalize docx: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path":  outPath,
		"mime_type":    "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"replacements": replacements,
	}), nil
}

func (n *DocxNode) executeCreate(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	title := getStringField(n.Action, "title", ctx.Variables)
	paragraphs := parseParagraphs(n.Action, "paragraphs", ctx.Variables)
	tables, err := parseTables(n.Action, "tables", ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	if err := ensureParentDir(outPath); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}

	docXML := buildDocumentXML(title, paragraphs, tables)

	outFile, err := os.Create(outPath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create docx '%s': %w", outPath, err)
	}
	defer outFile.Close()

	zw := zip.NewWriter(outFile)
	files := map[string]string{
		"[Content_Types].xml":          contentTypesXML,
		"_rels/.rels":                  rootRelsXML,
		"word/_rels/document.xml.rels": docRelsXML,
		"word/document.xml":            docXML,
	}
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			zw.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create zip entry '%s': %w", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			zw.Close()
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to write zip entry '%s': %w", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to finalize docx: %w", err)
	}

	return jsonResult(map[string]any{
		"output_path":     outPath,
		"mime_type":       "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"paragraph_count": len(paragraphs),
		"table_count":     len(tables),
	}), nil
}

func parseDocumentXML(data []byte) ([]string, [][][]string, string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))

	var paragraphs []string
	var tables [][][]string
	var allLines []string

	inTable := false
	inCell := false
	inParagraph := false
	inText := false

	var curPara strings.Builder
	var curTable [][]string
	var curRow []string
	var curCell []string

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, "", err
		}

		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				inTable = true
				curTable = nil
			case "tr":
				if inTable {
					curRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					curCell = nil
				}
			case "p":
				inParagraph = true
				curPara.Reset()
			case "t":
				if inParagraph {
					inText = true
				}
			case "tab":
				if inParagraph {
					curPara.WriteString("\t")
				}
			case "br":
				if inParagraph {
					curPara.WriteString("\n")
				}
			}
		case xml.CharData:
			if inText {
				curPara.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				text := strings.TrimSpace(curPara.String())
				if inCell {
					if text != "" {
						curCell = append(curCell, text)
					}
				} else if text != "" {
					paragraphs = append(paragraphs, text)
					allLines = append(allLines, text)
				}
				inParagraph = false
			case "tc":
				if inTable {
					curRow = append(curRow, strings.Join(curCell, " "))
					inCell = false
				}
			case "tr":
				if inTable {
					curTable = append(curTable, curRow)
					allLines = append(allLines, strings.Join(curRow, " | "))
				}
			case "tbl":
				if inTable {
					tables = append(tables, curTable)
					inTable = false
				}
			}
		}
	}

	return paragraphs, tables, strings.Join(allLines, "\n"), nil
}

func isWordTextPart(name string) bool {
	if name == "word/document.xml" {
		return true
	}
	return strings.HasPrefix(name, "word/header") || strings.HasPrefix(name, "word/footer")
}

// replaceDocxPlaceholders replaces {{key}} placeholders even when Word splits them across multiple XML runs.
var splitPlaceholderRe = regexp.MustCompile(`\{\{(?:<[^>]+>|\s)*([a-zA-Z0-9_.\-]+)(?:<[^>]+>|\s)*\}\}`)

func replaceDocxPlaceholders(xmlContent string, data map[string]string) (string, int) {
	count := 0
	// First handle direct matches cleanly
	for k, v := range data {
		escapedVal := xmlEscape(v)
		direct := "{{" + k + "}}"
		if n := strings.Count(xmlContent, direct); n > 0 {
			xmlContent = strings.ReplaceAll(xmlContent, direct, escapedVal)
			count += n
		}
	}
	// Then handle Word-split XML runs like {{</w:t></w:r><w:r><w:t>key</w:t></w:r><w:r><w:t>}}
	xmlContent = splitPlaceholderRe.ReplaceAllStringFunc(xmlContent, func(match string) string {
		sub := splitPlaceholderRe.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		if val, ok := data[sub[1]]; ok {
			count++
			return xmlEscape(val)
		}
		return match
	})
	return xmlContent, count
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func buildDocumentXML(title string, paragraphs []string, tables [][][]string) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	sb.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)

	if title != "" {
		sb.WriteString(`<w:p><w:r><w:rPr><w:b/><w:sz w:val="36"/></w:rPr><w:t xml:space="preserve">`)
		sb.WriteString(xmlEscape(title))
		sb.WriteString(`</w:t></w:r></w:p>`)
	}

	for _, p := range paragraphs {
		sb.WriteString(`<w:p><w:r><w:t xml:space="preserve">`)
		sb.WriteString(xmlEscape(p))
		sb.WriteString(`</w:t></w:r></w:p>`)
	}

	for _, tbl := range tables {
		sb.WriteString(`<w:tbl><w:tblPr><w:tblBorders>`)
		sb.WriteString(`<w:top w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		sb.WriteString(`<w:left w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		sb.WriteString(`<w:bottom w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		sb.WriteString(`<w:right w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		sb.WriteString(`<w:insideH w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		sb.WriteString(`<w:insideV w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		sb.WriteString(`</w:tblBorders></w:tblPr>`)
		for _, row := range tbl {
			sb.WriteString(`<w:tr>`)
			for _, cell := range row {
				sb.WriteString(`<w:tc><w:p><w:r><w:t xml:space="preserve">`)
				sb.WriteString(xmlEscape(cell))
				sb.WriteString(`</w:t></w:r></w:p></w:tc>`)
			}
			sb.WriteString(`</w:tr>`)
		}
		sb.WriteString(`</w:tbl>`)
	}

	sb.WriteString(`<w:sectPr/></w:body></w:document>`)
	return sb.String()
}

const contentTypesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

const docRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"/>`

func parseDataMap(action node.Action, key string, vars map[string]any) (map[string]string, error) {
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
		if val != nil {
			b, err := json.Marshal(val)
			if err != nil || json.Unmarshal(b, &rawMap) != nil {
				return nil, fmt.Errorf("invalid %s format", key)
			}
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

func parseParagraphs(action node.Action, key string, vars map[string]any) []string {
	val := node.FieldValue(action, key)
	switch v := val.(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			out = append(out, node.ParseTemplate(s, vars))
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, node.ParseTemplate(fmt.Sprintf("%v", item), vars))
		}
		return out
	case string:
		resolved := strings.TrimSpace(node.ParseTemplate(v, vars))
		if resolved == "" {
			return nil
		}
		if strings.HasPrefix(resolved, "[") {
			var arr []string
			if err := json.Unmarshal([]byte(resolved), &arr); err == nil {
				return arr
			}
		}
		lines := strings.Split(resolved, "\n")
		out := make([]string, 0, len(lines))
		for _, line := range lines {
			if t := strings.TrimSpace(line); t != "" {
				out = append(out, t)
			}
		}
		return out
	default:
		return nil
	}
}

func parseTables(action node.Action, key string, vars map[string]any) ([][][]string, error) {
	val := node.FieldValue(action, key)
	if val == nil {
		return nil, nil
	}
	var rawBytes []byte
	switch v := val.(type) {
	case string:
		resolved := strings.TrimSpace(node.ParseTemplate(v, vars))
		if resolved == "" || resolved == "[]" {
			return nil, nil
		}
		rawBytes = []byte(resolved)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("invalid tables format: %w", err)
		}
		rawBytes = b
	}

	// Try 3D array (multiple tables) first
	var multi [][][]string
	if err := json.Unmarshal(rawBytes, &multi); err == nil {
		return multi, nil
	}
	// Fallback: 2D array (single table)
	var single [][]string
	if err := json.Unmarshal(rawBytes, &single); err == nil {
		if len(single) == 0 {
			return nil, nil
		}
		return [][][]string{single}, nil
	}
	return nil, fmt.Errorf("tables must be a 2D array of strings (single table) or 3D array of strings")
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
