package docxnode

import (
	"context"
	"path/filepath"
	"strings"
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

func TestDocxCreateExtractAndFillTemplate(t *testing.T) {
	dir := t.TempDir()
	tplPath := filepath.Join(dir, "contract_template.docx")
	filledPath := filepath.Join(dir, "contract_filled.docx")

	// 1. Create template .docx with placeholders and a table
	createRes, err := (&DocxNode{Action: node.ActionFromMap(map[string]any{
		"type":       "create",
		"title":      "Service Agreement",
		"paragraphs": "Client: {{client_name}}\nDate: {{date}}",
		"tables": [][]string{
			{"Item", "Price"},
			{"Consulting", "{{price}}"},
		},
		"output_path": tplPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("create docx failed: %v", err)
	}
	if createRes.Response.(map[string]any)["output_path"] != tplPath {
		t.Fatalf("unexpected create response: %+v", createRes.Response)
	}

	// 2. Fill template (mail merge)
	fillRes, err := (&DocxNode{Action: node.ActionFromMap(map[string]any{
		"type":          "fill_template",
		"template_path": tplPath,
		"data": map[string]any{
			"client_name": "PT Sinar & Jaya",
			"date":        "2026-12-19",
			"price":       "Rp 10.000.000",
		},
		"output_path": filledPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("fill_template failed: %v", err)
	}
	if fillRes.Response.(map[string]any)["replacements"] != 3 {
		t.Fatalf("expected 3 replacements, got %+v", fillRes.Response)
	}

	// 3. Extract text from filled document
	extRes, err := (&DocxNode{Action: node.ActionFromMap(map[string]any{
		"type":      "extract_text",
		"file_path": filledPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("extract_text failed: %v", err)
	}
	m := extRes.Response.(map[string]any)
	text, _ := m["text"].(string)
	if !strings.Contains(text, "PT Sinar & Jaya") || !strings.Contains(text, "Rp 10.000.000") || m["table_count"] != 1 {
		t.Fatalf("unexpected extracted content: %+v", m)
	}
}

func TestDocxSplitRunReplacementAndStop(t *testing.T) {
	// Simulate Word splitting {{name}} across XML runs
	xmlIn := `<w:t>{{</w:t></w:r><w:r><w:t>name</w:t></w:r><w:r><w:t>}}</w:t>`
	out, count := replaceDocxPlaceholders(xmlIn, map[string]string{"name": "Budi"})
	if count != 1 || !strings.Contains(out, "Budi") {
		t.Fatalf("expected split run replacement, got count=%d out=%q", count, out)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := &DocxNode{Action: node.ActionFromMap(map[string]any{"type": "extract_text"})}
	if _, err := n.Execute(&node.NodeContext{Stop: ctx.Done(), Context: ctx}); err != node.ErrNodeStopped {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}
}
