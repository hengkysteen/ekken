package markdownnode

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"ekken/internal/features/workflow/node"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	xhtml "golang.org/x/net/html"
)

type MarkdownNode struct {
	Action node.Action
}

var mdEngine = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(
		html.WithHardWraps(),
		html.WithUnsafe(),
	),
)

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "markdown",
				Label:       "Markdown & HTML",
				Icon:        "https://www.svgrepo.com/show/368813/markdown.svg",
				Tags:        []string{"Documents"},
				Description: "Convert between HTML, Markdown, and clean plain text.",
			},
			DefaultAction: "markdown_to_html",
			Actions: []node.Action{
				{
					Type:         "html_to_text",
					Label:        "HTML to Plain Text",
					Description:  "Strip HTML tags into clean plain text",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "text/plain", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "html", Type: "string", Required: true, Label: "HTML Content"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "html", Component: "textarea", Flex: 24, Options: map[string]any{
								"rows":        6,
								"placeholder": "<h1>Hello</h1><p>World</p>",
							}},
						},
					},
				},
				{
					Type:         "html_to_markdown",
					Label:        "HTML to Markdown",
					Description:  "Convert HTML content into clean Markdown",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "text/markdown", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "html", Type: "string", Required: true, Label: "HTML Content"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "html", Component: "textarea", Flex: 24, Options: map[string]any{
								"rows":        6,
								"placeholder": "<h1>Title</h1><p>Some <strong>bold</strong> text.</p>",
							}},
						},
					},
				},
				{
					Type:         "markdown_to_html",
					Label:        "Markdown to HTML",
					Description:  "Convert Markdown into HTML ready for email bodies or PDF rendering",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "text/html", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "markdown", Type: "string", Required: true, Label: "Markdown Content"},
						{Key: "wrap_document", Type: "boolean", Default: false, Label: "Wrap HTML Document"},
						{Key: "title", Type: "string", Default: "", Label: "Document Title"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "markdown", Component: "textarea", Flex: 24, Options: map[string]any{
								"rows":        6,
								"placeholder": "# Report\n\n- Item 1\n- Item 2",
							}},
						},
						{
							{Key: "wrap_document", Component: "switch", Flex: 12, Options: map[string]any{
								"helper": "Wraps output in full <html> with clean default CSS (ideal for PDF from_html)",
							}},
							{Key: "title", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": "e.g. Monthly Report",
								"helper":      "Optional HTML <title> tag",
								"visible_if":  map[string]any{"field": "wrap_document", "values": []any{true}},
							}},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &MarkdownNode{Action: action}
		},
	})
}

func (n *MarkdownNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	switch n.Action.Type {
	case "html_to_text":
		return n.executeHTMLToText(ctx)
	case "html_to_markdown":
		return n.executeHTMLToMarkdown(ctx)
	case "markdown_to_html":
		return n.executeMarkdownToHTML(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown markdown action: %s", n.Action.Type)
	}
}

func (n *MarkdownNode) executeHTMLToText(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	raw := getStringField(n.Action, "html", ctx.Variables)
	if raw == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("html is required")
	}

	doc, err := xhtml.Parse(strings.NewReader(raw))
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to parse html: %w", err)
	}

	var sb strings.Builder
	extractPlainText(doc, &sb)
	cleaned := normalizeBlankLines(sb.String())

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: cleaned,
		Type:     &node.NodeResponseType{Mime: "text/plain", Charset: "utf-8"},
	}, nil
}

func (n *MarkdownNode) executeHTMLToMarkdown(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	raw := getStringField(n.Action, "html", ctx.Variables)
	if raw == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("html is required")
	}

	doc, err := xhtml.Parse(strings.NewReader(raw))
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to parse html: %w", err)
	}

	var sb strings.Builder
	renderMarkdown(doc, &sb, 0)
	cleaned := normalizeBlankLines(sb.String())

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: cleaned,
		Type:     &node.NodeResponseType{Mime: "text/markdown", Charset: "utf-8"},
	}, nil
}

func (n *MarkdownNode) executeMarkdownToHTML(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	raw := getStringField(n.Action, "markdown", ctx.Variables)
	if raw == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("markdown is required")
	}

	var buf bytes.Buffer
	if err := mdEngine.Convert([]byte(raw), &buf); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to convert markdown: %w", err)
	}

	out := strings.TrimSpace(buf.String())
	if getBoolField(n.Action, "wrap_document", false) {
		title := getStringField(n.Action, "title", ctx.Variables)
		out = wrapStyledHTML(title, out)
	}

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: out,
		Type:     &node.NodeResponseType{Mime: "text/html", Charset: "utf-8"},
	}, nil
}

func extractPlainText(n *xhtml.Node, sb *strings.Builder) {
	if n.Type == xhtml.ElementNode {
		switch strings.ToLower(n.Data) {
		case "script", "style", "noscript", "head":
			return
		case "br":
			sb.WriteString("\n")
			return
		case "p", "div", "section", "article", "header", "footer", "h1", "h2", "h3", "h4", "h5", "h6", "li", "tr", "blockquote", "pre":
			if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
				sb.WriteString("\n")
			}
		}
	}
	if n.Type == xhtml.TextNode {
		text := collapseInlineSpaces(n.Data)
		if text != "" {
			if sb.Len() > 0 {
				last := sb.String()[sb.Len()-1]
				if last == '\n' || last == ' ' {
					text = strings.TrimLeft(text, " ")
				}
			} else {
				text = strings.TrimLeft(text, " ")
			}
			sb.WriteString(text)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		extractPlainText(c, sb)
	}
	if n.Type == xhtml.ElementNode {
		switch strings.ToLower(n.Data) {
		case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "li", "tr", "blockquote", "pre":
			if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
				sb.WriteString("\n")
			}
		case "td", "th":
			sb.WriteString("\t")
		}
	}
}

func renderMarkdown(n *xhtml.Node, sb *strings.Builder, listDepth int) {
	switch n.Type {
	case xhtml.TextNode:
		text := collapseInlineSpaces(n.Data)
		if text != "" {
			sb.WriteString(text)
		}
		return
	case xhtml.ElementNode:
		tag := strings.ToLower(n.Data)
		switch tag {
		case "script", "style", "noscript", "head":
			return
		case "h1", "h2", "h3", "h4", "h5", "h6":
			level := int(tag[1] - '0')
			sb.WriteString("\n\n" + strings.Repeat("#", level) + " ")
			renderChildren(n, sb, listDepth)
			sb.WriteString("\n\n")
			return
		case "p":
			sb.WriteString("\n\n")
			renderChildren(n, sb, listDepth)
			sb.WriteString("\n\n")
			return
		case "br":
			sb.WriteString("  \n")
			return
		case "hr":
			sb.WriteString("\n\n---\n\n")
			return
		case "strong", "b":
			inner := strings.TrimSpace(renderSubtreeToString(n, listDepth))
			if inner != "" {
				sb.WriteString("**" + inner + "**")
			}
			return
		case "em", "i":
			inner := strings.TrimSpace(renderSubtreeToString(n, listDepth))
			if inner != "" {
				sb.WriteString("*" + inner + "*")
			}
			return
		case "del", "s":
			inner := strings.TrimSpace(renderSubtreeToString(n, listDepth))
			if inner != "" {
				sb.WriteString("~~" + inner + "~~")
			}
			return
		case "code":
			if n.Parent != nil && strings.EqualFold(n.Parent.Data, "pre") {
				sb.WriteString(rawText(n))
			} else {
				sb.WriteString("`" + strings.TrimSpace(rawText(n)) + "`")
			}
			return
		case "pre":
			code := strings.Trim(rawText(n), "\n")
			sb.WriteString("\n\n```\n" + code + "\n```\n\n")
			return
		case "blockquote":
			inner := strings.TrimSpace(renderSubtreeToString(n, listDepth))
			if inner != "" {
				sb.WriteString("\n\n")
				for _, line := range strings.Split(inner, "\n") {
					sb.WriteString("> " + strings.TrimSpace(line) + "\n")
				}
				sb.WriteString("\n")
			}
			return
		case "a":
			href := getAttr(n, "href")
			label := strings.TrimSpace(renderSubtreeToString(n, listDepth))
			if label == "" {
				label = href
			}
			if href != "" {
				sb.WriteString(fmt.Sprintf("[%s](%s)", label, href))
			} else {
				sb.WriteString(label)
			}
			return
		case "img":
			src := getAttr(n, "src")
			alt := getAttr(n, "alt")
			if src != "" {
				sb.WriteString(fmt.Sprintf("![%s](%s)", alt, src))
			}
			return
		case "ul", "ol":
			sb.WriteString("\n")
			idx := 1
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == xhtml.ElementNode && strings.EqualFold(c.Data, "li") {
					indent := strings.Repeat("  ", listDepth)
					prefix := "- "
					if tag == "ol" {
						prefix = fmt.Sprintf("%d. ", idx)
						idx++
					}
					itemText := strings.TrimSpace(renderSubtreeToString(c, listDepth+1))
					sb.WriteString(indent + prefix + itemText + "\n")
				}
			}
			sb.WriteString("\n")
			return
		case "table":
			renderTableMarkdown(n, sb)
			return
		}
	}

	renderChildren(n, sb, listDepth)
}

func renderChildren(n *xhtml.Node, sb *strings.Builder, listDepth int) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		renderMarkdown(c, sb, listDepth)
	}
}

func renderSubtreeToString(n *xhtml.Node, listDepth int) string {
	var b strings.Builder
	renderChildren(n, &b, listDepth)
	return b.String()
}

func renderTableMarkdown(table *xhtml.Node, sb *strings.Builder) {
	var rows [][]string
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur.Type == xhtml.ElementNode && strings.EqualFold(cur.Data, "tr") {
			var row []string
			for c := cur.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == xhtml.ElementNode && (strings.EqualFold(c.Data, "th") || strings.EqualFold(c.Data, "td")) {
					cell := strings.TrimSpace(strings.ReplaceAll(renderSubtreeToString(c, 0), "\n", " "))
					row = append(row, cell)
				}
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(table)
	if len(rows) == 0 {
		return
	}

	sb.WriteString("\n\n")
	for i, row := range rows {
		sb.WriteString("| " + strings.Join(row, " | ") + " |\n")
		if i == 0 {
			seps := make([]string, len(row))
			for j := range seps {
				seps[j] = "---"
			}
			sb.WriteString("| " + strings.Join(seps, " | ") + " |\n")
		}
	}
	sb.WriteString("\n")
}

func rawText(n *xhtml.Node) string {
	var sb strings.Builder
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur.Type == xhtml.TextNode {
			sb.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

func getAttr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

var inlineSpaceRe = regexp.MustCompile(`[ \t\r\n]+`)
var multiNewlineRe = regexp.MustCompile(`\n{3,}`)

func collapseInlineSpaces(s string) string {
	return inlineSpaceRe.ReplaceAllString(s, " ")
}

func normalizeBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	joined := strings.Join(lines, "\n")
	joined = multiNewlineRe.ReplaceAllString(joined, "\n\n")
	return strings.TrimSpace(joined)
}

func wrapStyledHTML(title, body string) string {
	if title == "" {
		title = "Document"
	}
	return fmt.Sprintf(`<!doctype html>
<html>
<head>
<meta charset="utf-8">
<title>%s</title>
<style>
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; line-height: 1.6; color: #1e293b; max-width: 820px; margin: 0 auto; padding: 24px; }
h1, h2, h3 { color: #0f172a; margin-top: 1.4em; }
table { border-collapse: collapse; width: 100%%; margin: 16px 0; }
th, td { border: 1px solid #cbd5e1; padding: 8px 12px; text-align: left; }
th { background: #f8fafc; }
code { background: #f1f5f9; padding: 2px 5px; border-radius: 4px; font-size: 0.9em; }
pre { background: #0f172a; color: #e2e8f0; padding: 14px; border-radius: 6px; overflow-x: auto; }
pre code { background: transparent; padding: 0; color: inherit; }
blockquote { border-left: 4px solid #94a3b8; margin: 12px 0; padding: 4px 16px; color: #475569; }
</style>
</head>
<body>
%s
</body>
</html>`, title, body)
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

func getBoolField(action node.Action, key string, fallback bool) bool {
	if b, ok := node.FieldValue(action, key).(bool); ok {
		return b
	}
	return fallback
}
