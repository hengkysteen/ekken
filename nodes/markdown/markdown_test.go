package markdownnode

import (
	"context"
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

func TestMarkdownConversions(t *testing.T) {
	// 1. markdown_to_html (GFM table + styled wrapper)
	mdInput := "# Monthly Summary\n\nTotal revenue is **Rp 25.000.000**.\n\n| Item | Qty |\n| --- | --- |\n| Widget | 10 |\n"
	htmlRes, err := (&MarkdownNode{Action: node.ActionFromMap(map[string]any{
		"type":          "markdown_to_html",
		"markdown":      mdInput,
		"wrap_document": true,
		"title":         "Summary",
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("markdown_to_html failed: %v", err)
	}
	htmlOut, _ := htmlRes.Response.(string)
	if !strings.Contains(htmlOut, "<!doctype html>") || !strings.Contains(htmlOut, "<h1>Monthly Summary</h1>") || !strings.Contains(htmlOut, "<table>") {
		t.Fatalf("unexpected html output: %q", htmlOut)
	}

	// 2. html_to_markdown
	mdRes, err := (&MarkdownNode{Action: node.ActionFromMap(map[string]any{
		"type": "html_to_markdown",
		"html": `<html><head><style>body{color:red}</style></head><body><h1>Hello</h1><p>Visit <a href="https://ekken.dev">Ekken</a> for <strong>fast</strong> workflows.</p><ul><li>One</li><li>Two</li></ul></body></html>`,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("html_to_markdown failed: %v", err)
	}
	mdOut, _ := mdRes.Response.(string)
	if !strings.Contains(mdOut, "# Hello") || !strings.Contains(mdOut, "[Ekken](https://ekken.dev)") || !strings.Contains(mdOut, "**fast**") || !strings.Contains(mdOut, "- One") {
		t.Fatalf("unexpected markdown output: %q", mdOut)
	}
	if strings.Contains(mdOut, "color:red") {
		t.Fatalf("expected <style> to be stripped, got: %q", mdOut)
	}

	// 3. html_to_text
	txtRes, err := (&MarkdownNode{Action: node.ActionFromMap(map[string]any{
		"type": "html_to_text",
		"html": `<div><script>alert(1)</script><h2>Notice</h2><p>Order <b>#123</b> shipped.</p></div>`,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("html_to_text failed: %v", err)
	}
	txtOut, _ := txtRes.Response.(string)
	if !strings.Contains(txtOut, "Notice") || !strings.Contains(txtOut, "Order #123 shipped.") || strings.Contains(txtOut, "alert") {
		t.Fatalf("unexpected plain text output: %q", txtOut)
	}
}

func TestMarkdownStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := &MarkdownNode{Action: node.ActionFromMap(map[string]any{"type": "html_to_text"})}
	if _, err := n.Execute(&node.NodeContext{Stop: ctx.Done(), Context: ctx}); err != node.ErrNodeStopped {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}
}
