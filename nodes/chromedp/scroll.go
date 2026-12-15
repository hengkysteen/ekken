package chromedpnode

import (
	"context"
	"fmt"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/chromedp"
)

func (n *BrowserNode) scroll(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	mode := stringField(n.Action, "mode")
	if mode == "" {
		mode = "to_selector"
	}

	switch mode {
	case "to_selector":
		target, err := n.getSelectorTarget(ctx, tabCtx)
		if err != nil {
			return node.NodeExecutionResult{}, err
		}
		err = chromedp.Run(tabCtx, chromedp.ScrollIntoView(target.Selector, target.QueryOptions...))
		return node.NodeExecutionResult{Handle: "success"}, err
	case "by":
		x := numberField(n.Action, "x", 0)
		y := numberField(n.Action, "y", 600)
		return node.NodeExecutionResult{Handle: "success"}, chromedp.Run(tabCtx, chromedp.Evaluate(fmt.Sprintf(
			`window.scrollBy(%f, %f)`, x, y,
		), nil))
	case "top":
		return node.NodeExecutionResult{Handle: "success"}, chromedp.Run(tabCtx, chromedp.Evaluate(`window.scrollTo(0, 0)`, nil))
	case "bottom":
		return node.NodeExecutionResult{Handle: "success"}, chromedp.Run(tabCtx, chromedp.Evaluate(`window.scrollTo(0, document.documentElement.scrollHeight || document.body.scrollHeight)`, nil))
	case "until_selector":
		return n.scrollUntilSelector(ctx, tabCtx)
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown scroll mode: %s", mode)
	}
}

func (n *BrowserNode) scrollUntilSelector(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	target, err := n.getSelectorTarget(ctx, tabCtx)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	x := numberField(n.Action, "x", 0)
	y := numberField(n.Action, "y", 600)
	maxAttempts := intActionField(n.Action, "max_attempts", 20)
	if maxAttempts <= 0 {
		maxAttempts = 20
	}

	checkJS := buildScopedJS(target, `return true;`)
	for i := 0; i < maxAttempts; i++ {
		var found bool
		if err := chromedp.Run(tabCtx, chromedp.Evaluate(checkJS, &found)); err != nil {
			return node.NodeExecutionResult{}, err
		}
		if found {
			return node.NodeExecutionResult{Handle: "success"}, nil
		}
		if err := chromedp.Run(tabCtx, chromedp.Evaluate(fmt.Sprintf(
			`window.scrollBy(%f, %f)`, x, y,
		), nil)); err != nil {
			return node.NodeExecutionResult{}, err
		}

		select {
		case <-tabCtx.Done():
			return node.NodeExecutionResult{}, tabCtx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return node.NodeExecutionResult{}, fmt.Errorf("selector not found after %d scroll attempts: %s", maxAttempts, target.Selector)
}

var ScrollAction = node.Action{
	Type:        "scroll",
	Label:       "Scroll",
	Description: "Scroll the page or an element into view",
	Fields: []node.NodeField{
		{Key: "mode", Type: "string", Default: "to_selector", Label: "Mode", Options: []map[string]string{
			{"label": "To Selector", "value": "to_selector"},
			{"label": "By Offset", "value": "by"},
			{"label": "Top", "value": "top"},
			{"label": "Bottom", "value": "bottom"},
			{"label": "Until Selector", "value": "until_selector"},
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
		{Key: "x", Type: "number", Default: 0, Label: "X"},
		{Key: "y", Type: "number", Default: 600, Label: "Y"},
		{Key: "max_attempts", Type: "number", Default: 20, Label: "Max Attempts"},
	},
	AutoLayout: [][]node.AutoLayout{
		{
			{Key: "mode", Component: "select", Flex: 24},
		},
		{
			{Key: "selector_type", Component: "select", Flex: 8},
			{Key: "selector", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "div.target-element"}},
		},
		{
			{Key: "frame_selector_type", Component: "select", Flex: 8},
			{Key: "frame_selector", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "iframe#app-frame"}},
		},
		{
			{Key: "x", Component: "number", Flex: 8},
			{Key: "y", Component: "number", Flex: 8},
			{Key: "max_attempts", Component: "number", Flex: 8},
		},
	},
}
