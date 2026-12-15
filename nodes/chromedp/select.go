package chromedpnode

import (
	"context"
	"fmt"
	"strconv"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/chromedp"
)

func (n *BrowserNode) selectOption(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	target, err := n.getSelectorTarget(ctx, tabCtx)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	if err := chromedp.Run(tabCtx, chromedp.WaitReady(target.Selector, target.QueryOptions...)); err != nil {
		return node.NodeExecutionResult{}, err
	}

	by := stringField(n.Action, "by")
	if by == "" {
		by = "value"
	}
	value := node.ParseTemplate(stringField(n.Action, "value"), ctx.Variables)
	index := intActionField(n.Action, "index", 0)

	var ok bool
	if err := chromedp.Run(tabCtx, chromedp.Evaluate(buildSelectOptionJS(target, by, value, index), &ok)); err != nil {
		return node.NodeExecutionResult{}, err
	}
	if !ok {
		return node.NodeExecutionResult{}, fmt.Errorf("select option not found by %s", by)
	}
	return node.NodeExecutionResult{Handle: "success"}, nil
}

func buildSelectOptionJS(target selectorTarget, by, value string, index int) string {
	return buildScopedJS(target, fmt.Sprintf(`
		if (!el || el.tagName !== 'SELECT') return false;
		var options = Array.from(el.options || []);
		var option = null;
		switch (%s) {
		case "value":
			option = options.find(function(item) { return item.value === %s; });
			break;
		case "label":
			option = options.find(function(item) {
				return (item.label || item.textContent || '').trim() === %s;
			});
			break;
		case "index":
			option = options[%d];
			break;
		default:
			return false;
		}
		if (!option) return false;
		el.value = option.value;
		option.selected = true;
		el.dispatchEvent(new Event('input', { bubbles: true }));
		el.dispatchEvent(new Event('change', { bubbles: true }));
	`, strconv.Quote(by), strconv.Quote(value), strconv.Quote(value), index))
}

var SelectAction = node.Action{
	Type:        "select",
	Label:       "Select",
	Description: "Select an option from a HTML select element",
	Fields: []node.NodeField{
		{Key: "selector_type", Type: "string", Default: "css", Label: "Selector Type", Options: []map[string]string{
			{"label": "CSS", "value": "css"},
			{"label": "XPath", "value": "xpath"},
		}},
		{Key: "selector", Type: "string", Required: true, Label: "Selector"},
		{Key: "frame_selector_type", Type: "string", Default: "css", Label: "Frame Selector Type", Options: []map[string]string{
			{"label": "CSS", "value": "css"},
			{"label": "XPath", "value": "xpath"},
		}},
		{Key: "frame_selector", Type: "string", Label: "Frame Selector"},
		{Key: "by", Type: "string", Default: "value", Label: "By", Options: []map[string]string{
			{"label": "Value", "value": "value"},
			{"label": "Label", "value": "label"},
			{"label": "Index", "value": "index"},
		}},
		{Key: "value", Type: "string", Label: "Value"},
		{Key: "index", Type: "number", Default: 0, Label: "Index"},
	},
	AutoLayout: [][]node.AutoLayout{
		{
			{Key: "selector_type", Component: "select", Flex: 8},
			{Key: "selector", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "select#country"}},
		},
		{
			{Key: "frame_selector_type", Component: "select", Flex: 8},
			{Key: "frame_selector", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "iframe#app-frame"}},
		},
		{
			{Key: "by", Component: "select", Flex: 24},
		},
		{
			{Key: "value", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "US"}},
			{Key: "index", Component: "number", Flex: 8},
		},
	},
}
