package chromedpnode

import (
	"context"
	"fmt"
	"strconv"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/chromedp"
)

func (n *BrowserNode) extract(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	mode := stringField(n.Action, "mode")
	if mode == "" {
		mode = "text"
	}

	switch mode {
	case "current_url":
		var url string
		if err := chromedp.Run(tabCtx, chromedp.Location(&url)); err != nil {
			return node.NodeExecutionResult{}, err
		}
		return jsonResult(url), nil
	case "page_title":
		var title string
		if err := chromedp.Run(tabCtx, chromedp.Title(&title)); err != nil {
			return node.NodeExecutionResult{}, err
		}
		return jsonResult(title), nil
	}

	target, err := n.getSelectorTarget(ctx, tabCtx)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	switch mode {
	case "text":
		var value string
		if target.FrameSelector != "" {
			// Native chromedp.Text + FromNode cannot traverse into iframe browsing contexts.
			// Use JS with frameEl.contentDocument instead.
			err = chromedp.Run(tabCtx, chromedp.Evaluate(buildExtractSingleTextJS(target), &value))
		} else {
			err = chromedp.Run(tabCtx, chromedp.Text(target.Selector, &value, target.QueryOptions...))
		}
		return jsonResult(value), err
	case "attribute":
		attr := node.ParseTemplate(stringField(n.Action, "attribute"), ctx.Variables)
		if attr == "" {
			return node.NodeExecutionResult{}, fmt.Errorf("attribute is required")
		}
		if target.FrameSelector != "" {
			var value string
			err = chromedp.Run(tabCtx, chromedp.Evaluate(buildExtractAttributeJS(target, attr), &value))
			return jsonResult(value), err
		}
		var value string
		var ok bool
		err = chromedp.Run(tabCtx, chromedp.AttributeValue(target.Selector, attr, &value, &ok, target.QueryOptions...))
		if err != nil {
			return node.NodeExecutionResult{}, err
		}
		if !ok {
			return node.NodeExecutionResult{}, fmt.Errorf("attribute %q not found for selector %s", attr, target.Selector)
		}
		return jsonResult(value), nil
	case "value":
		var value string
		if target.FrameSelector != "" {
			err = chromedp.Run(tabCtx, chromedp.Evaluate(buildExtractPropertyJS(target, "value"), &value))
		} else {
			err = chromedp.Run(tabCtx, chromedp.Value(target.Selector, &value, target.QueryOptions...))
		}
		return jsonResult(value), err
	case "html":
		var value string
		if target.FrameSelector != "" {
			err = chromedp.Run(tabCtx, chromedp.Evaluate(buildExtractPropertyJS(target, "outerHTML"), &value))
		} else {
			err = chromedp.Run(tabCtx, chromedp.OuterHTML(target.Selector, &value, target.QueryOptions...))
		}
		return jsonResult(value), err
	case "list_text":
		var values []string
		err = chromedp.Run(tabCtx, chromedp.Evaluate(buildExtractListTextJS(target), &values))
		return jsonResult(values), err
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown extract mode: %s", mode)
	}
}

// buildExtractSingleTextJS extracts textContent of the first matching element,
// navigating into an iframe's contentDocument when frame_selector is set.
func buildExtractSingleTextJS(target selectorTarget) string {
	return buildScopedSingleElementJS(target, `return el ? (el.textContent || '') : '';`)
}

// buildExtractAttributeJS extracts a named attribute of the first matching element.
func buildExtractAttributeJS(target selectorTarget, attr string) string {
	quotedAttr := strconv.Quote(attr)
	return buildScopedSingleElementJS(target, fmt.Sprintf(`return el ? (el.getAttribute(%s) || '') : '';`, quotedAttr))
}

// buildExtractPropertyJS extracts a JS property (e.g. "value", "outerHTML") of the first matching element.
func buildExtractPropertyJS(target selectorTarget, prop string) string {
	return buildScopedSingleElementJS(target, fmt.Sprintf(`return el ? (el.%s || '') : '';`, prop))
}

// buildScopedSingleElementJS builds a self-invoking JS function that finds a single element,
// optionally scoped inside an iframe via frameEl.contentDocument.
func buildScopedSingleElementJS(target selectorTarget, body string) string {
	frameSetup := `var root = document;`
	if target.FrameSelector != "" {
		frameSetup = fmt.Sprintf(`var frameEl = %s;
			if (!frameEl || !frameEl.contentDocument) return '';
			var root = frameEl.contentDocument;`,
			buildElementLookup("document", target.FrameSelector, target.FrameSelectorType, false))
	}
	return fmt.Sprintf(`
		(function() {
			%s
			var el = %s;
			%s
		})()
	`, frameSetup, buildElementLookup("root", target.Selector, target.SelectorType, false), body)
}

func buildExtractListTextJS(target selectorTarget) string {
	return buildScopedElementsJS(target, `
		return elements.map(function(item) { return item.textContent || ''; });
	`)
}

func buildScopedElementsJS(target selectorTarget, body string) string {
	frameSetup := `var root = document;`
	if target.FrameSelector != "" {
		frameSetup = fmt.Sprintf(`var frameEl = %s;
			if (!frameEl || !frameEl.contentDocument) return [];
			var root = frameEl.contentDocument;`,
			buildElementLookup("document", target.FrameSelector, target.FrameSelectorType, false))
	}

	return fmt.Sprintf(`
		(function() {
			%s
			var elements = %s;
			%s
		})()
	`, frameSetup, buildElementsLookup("root", target.Selector, target.SelectorType), body)
}

func buildElementsLookup(root, selector, selectorType string) string {
	quotedSelector := strconv.Quote(selector)
	if selectorType == "xpath" {
		return fmt.Sprintf(`(function() {
			var result = %s.evaluate(%s, %s, null, XPathResult.ORDERED_NODE_ITERATOR_TYPE, null);
			var nodes = [];
			var node;
			while ((node = result.iterateNext())) nodes.push(node);
			return nodes;
		})()`, root, quotedSelector, root)
	}
	return fmt.Sprintf("Array.from(%s.querySelectorAll(%s))", root, quotedSelector)
}

var ExtractAction = node.Action{
	Type:         "extract",
	Label:        "Extract",
	Description:  "Extract data from the page",
	HasResponse:  true,
	ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	Fields: []node.NodeField{
		{Key: "mode", Type: "string", Default: "text", Label: "Mode", Options: []map[string]string{
			{"label": "Text", "value": "text"},
			{"label": "Attribute", "value": "attribute"},
			{"label": "Value", "value": "value"},
			{"label": "HTML", "value": "html"},
			{"label": "List Text", "value": "list_text"},
			{"label": "Current URL", "value": "current_url"},
			{"label": "Page Title", "value": "page_title"},
		}},
		{Key: "selector_type", Type: "string", Default: "css", Label: "Selector Type", Options: []map[string]string{
			{"label": "CSS", "value": "css"},
			{"label": "XPath", "value": "xpath"},
		}},
		{Key: "selector", Type: "string", Label: "Selector"},
		{Key: "frame_selector_type", Type: "string", Default: "css", Label: "Frame Selector Type", Options: []map[string]string{
			{"label": "CSS", "value": "css"},
			{"label": "XPath", "value": "xpath"},
		}},
		{Key: "frame_selector", Type: "string", Label: "Frame Selector"},
		{Key: "attribute", Type: "string", Label: "Attribute"},
	},
	AutoLayout: [][]node.AutoLayout{
		{
			{Key: "mode", Component: "select", Flex: 24},
		},
		{
			{Key: "selector_type", Component: "select", Flex: 8},
			{Key: "selector", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "span.price"}},
		},
		{
			{Key: "frame_selector_type", Component: "select", Flex: 8},
			{Key: "frame_selector", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "iframe#app-frame"}},
		},
		{
			{Key: "attribute", Component: "input", Flex: 24, Options: map[string]any{"placeholder": "href"}},
		},
	},
}

