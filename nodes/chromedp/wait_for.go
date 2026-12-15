package chromedpnode

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"sync"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func (n *BrowserNode) waitFor(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	condition := stringField(n.Action, "condition")
	if condition == "" {
		condition = "selector_visible"
	}

	var err error
	switch condition {
	case "selector_exists":
		var target selectorTarget
		target, err = n.getSelectorTarget(ctx, tabCtx)
		if err == nil {
			err = chromedp.Run(tabCtx, chromedp.WaitReady(target.Selector, target.QueryOptions...))
		}
	case "selector_visible":
		var target selectorTarget
		target, err = n.getSelectorTarget(ctx, tabCtx)
		if err == nil {
			err = chromedp.Run(tabCtx, chromedp.WaitVisible(target.Selector, target.QueryOptions...))
		}
	case "selector_hidden":
		var target selectorTarget
		target, err = n.getSelectorTarget(ctx, tabCtx)
		if err == nil {
			err = chromedp.Run(tabCtx, chromedp.WaitNotVisible(target.Selector, target.QueryOptions...))
		}
	case "text_contains":
		var target selectorTarget
		target, err = n.getSelectorTarget(ctx, tabCtx)
		if err == nil {
			text := node.ParseTemplate(stringField(n.Action, "text"), ctx.Variables)
			err = pollExpression(tabCtx, buildScopedJS(target, fmt.Sprintf(
				`return (el.textContent || '').includes(%s);`,
				strconv.Quote(text),
			)))
		}
	case "url_contains":
		url := node.ParseTemplate(stringField(n.Action, "url"), ctx.Variables)
		err = pollExpression(tabCtx, fmt.Sprintf("location.href.includes(%s)", strconv.Quote(url)))
	case "url_equals":
		url := node.ParseTemplate(stringField(n.Action, "url"), ctx.Variables)
		err = pollExpression(tabCtx, fmt.Sprintf("location.href === %s", strconv.Quote(url)))
	case "url_regex":
		pattern := node.ParseTemplate(stringField(n.Action, "url"), ctx.Variables)
		if _, compileErr := regexp.Compile(pattern); compileErr != nil {
			err = fmt.Errorf("invalid url regex: %w", compileErr)
		} else {
			err = pollExpression(tabCtx, fmt.Sprintf("new RegExp(%s).test(location.href)", strconv.Quote(pattern)))
		}
	case "document_ready":
		err = pollExpression(tabCtx, `document.readyState === "interactive" || document.readyState === "complete"`)
	case "network_idle":
		idle := time.Duration(intActionField(n.Action, "idle_ms", 500)) * time.Millisecond
		err = waitNetworkIdle(tabCtx, idle)
	case "js_predicate":
		script := node.ParseTemplate(stringField(n.Action, "script"), ctx.Variables)
		if script == "" {
			err = fmt.Errorf("script is required for js_predicate")
		} else {
			err = pollExpression(tabCtx, script)
		}
	default:
		err = fmt.Errorf("unknown wait_for condition: %s", condition)
	}
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	return node.NodeExecutionResult{Handle: "success"}, nil
}

func pollExpression(tabCtx context.Context, expression string) error {
	var ok bool
	return chromedp.Run(tabCtx, chromedp.Poll(expression, &ok))
}

func waitNetworkIdle(tabCtx context.Context, idle time.Duration) error {
	var mu sync.Mutex
	active := 0
	lastActivity := time.Now()

	chromedp.ListenTarget(tabCtx, func(ev any) {
		mu.Lock()
		defer mu.Unlock()

		switch ev.(type) {
		case *network.EventRequestWillBeSent:
			active++
			lastActivity = time.Now()
		case *network.EventLoadingFinished, *network.EventLoadingFailed:
			if active > 0 {
				active--
			}
			lastActivity = time.Now()
		}
	})

	if err := chromedp.Run(tabCtx, network.Enable()); err != nil {
		return err
	}

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-tabCtx.Done():
			return tabCtx.Err()
		case <-ticker.C:
			mu.Lock()
			quiet := active == 0 && time.Since(lastActivity) >= idle
			mu.Unlock()
			if quiet {
				return nil
			}
		}
	}
}

var WaitForAction = node.Action{
	Type:        "wait_for",
	Label:       "Wait For",
	Description: "Wait until a browser condition is true",
	Fields: []node.NodeField{
		{Key: "condition", Type: "string", Default: "selector_visible", Label: "Condition", Options: []map[string]string{
			{"label": "Selector Exists", "value": "selector_exists"},
			{"label": "Selector Visible", "value": "selector_visible"},
			{"label": "Selector Hidden", "value": "selector_hidden"},
			{"label": "Text Contains", "value": "text_contains"},
			{"label": "URL Contains", "value": "url_contains"},
			{"label": "URL Equals", "value": "url_equals"},
			{"label": "URL Regex", "value": "url_regex"},
			{"label": "Document Ready", "value": "document_ready"},
			{"label": "Network Idle", "value": "network_idle"},
			{"label": "JS Predicate", "value": "js_predicate"},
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
		{Key: "text", Type: "string", Label: "Text"},
		{Key: "url", Type: "string", Label: "URL"},
		{Key: "script", Type: "string", Label: "Script"},
		{Key: "idle_ms", Type: "number", Default: 500, Label: "Idle (ms)"},
	},
	AutoLayout: [][]node.AutoLayout{
		{
			{Key: "condition", Component: "select", Flex: 24},
		},
		{
			{Key: "selector_type", Component: "select", Flex: 8, Options: map[string]any{
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"selector_exists", "selector_visible", "selector_hidden", "text_contains"},
				},
			}},
			{Key: "selector", Component: "input", Flex: 16, Options: map[string]any{
				"placeholder": "div.target-element",
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"selector_exists", "selector_visible", "selector_hidden", "text_contains"},
				},
			}},
		},
		{
			{Key: "frame_selector_type", Component: "select", Flex: 8, Options: map[string]any{
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"selector_exists", "selector_visible", "selector_hidden", "text_contains"},
				},
			}},
			{Key: "frame_selector", Component: "input", Flex: 16, Options: map[string]any{
				"placeholder": "iframe#app-frame",
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"selector_exists", "selector_visible", "selector_hidden", "text_contains"},
				},
			}},
		},
		{
			{Key: "text", Component: "input", Flex: 12, Options: map[string]any{
				"placeholder": "expected text",
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"text_contains"},
				},
			}},
			{Key: "url", Component: "input", Flex: 12, Options: map[string]any{
				"placeholder": "https://example.com",
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"url_contains", "url_equals", "url_regex"},
				},
			}},
		},
		{
			{Key: "script", Component: "textarea", Flex: 24, Options: map[string]any{
				"rows": 3,
				"placeholder": "() => window.someGlobalVariable === true",
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"js_predicate"},
				},
			}},
		},
		{
			{Key: "idle_ms", Component: "number", Flex: 24, Options: map[string]any{
				"helper": "Network idle quiet period in milliseconds",
				"visible_if": map[string]any{
					"field": "condition",
					"values": []string{"network_idle"},
				},
			}},
		},
	},
}
