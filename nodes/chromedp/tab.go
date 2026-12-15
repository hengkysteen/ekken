package chromedpnode

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/nodes/chrome"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

type tabInfo struct {
	Index  int    `json:"index"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Active bool   `json:"active"`
}

func (n *BrowserNode) tab(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	operation := stringField(n.Action, "operation")
	if operation == "" {
		operation = "new"
	}

	switch operation {
	case "new":
		session, err := n.openNewBrowserTab(tabCtx)
		if err != nil {
			return node.NodeExecutionResult{}, err
		}
		tabs := browserTabs(ctx)
		tabs = append(tabs, *session)
		setBrowserTabs(ctx, tabs)
		setActiveBrowserTab(ctx, len(tabs)-1, *session)
		ctx.OnCleanup = append(ctx.OnCleanup, session.Cancel)
		return jsonResult(map[string]any{"index": len(tabs) - 1, "count": len(tabs)}), nil
	case "switch_index":
		index := intActionField(n.Action, "index", 0)
		tabs := browserTabs(ctx)
		if index < 0 || index >= len(tabs) {
			return node.NodeExecutionResult{}, fmt.Errorf("tab index out of range: %d", index)
		}
		setActiveBrowserTab(ctx, index, tabs[index])
		return jsonResult(map[string]any{"index": index, "count": len(tabs)}), nil
	case "switch_url_contains", "switch_title_contains":
		text := node.ParseTemplate(stringField(n.Action, "text"), ctx.Variables)
		if text == "" {
			return node.NodeExecutionResult{}, fmt.Errorf("text is required")
		}
		return n.switchTabByText(ctx, operation, text)
	case "close_current":
		return closeCurrentTab(ctx)
	case "wait_new":
		return n.waitNewTab(ctx, tabCtx)
	case "list":
		return jsonResult(listTabs(ctx)), nil
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown tab operation: %s", operation)
	}
}

func (n *BrowserNode) waitNewTab(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	tabs := browserTabs(ctx)
	known := knownTabTargetIDs(tabs)
	var openerID target.ID
	if c := chromedp.FromContext(tabCtx); c != nil && c.Target != nil {
		openerID = c.Target.TargetID
	}

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Context.Done():
			return node.NodeExecutionResult{}, ctx.Context.Err()
		case <-tabCtx.Done():
			return node.NodeExecutionResult{}, tabCtx.Err()
		case <-ticker.C:
			targets, err := browserTargets(tabCtx)
			if err != nil {
				return node.NodeExecutionResult{}, err
			}
			item := selectNewTabTarget(targets, known, openerID)
			if item == nil {
				continue
			}

			session, err := n.attachTabTarget(tabCtx, item.TargetID)
			if err != nil {
				return node.NodeExecutionResult{}, err
			}
			tabs = append(tabs, session)
			setBrowserTabs(ctx, tabs)
			setActiveBrowserTab(ctx, len(tabs)-1, session)
			ctx.OnCleanup = append(ctx.OnCleanup, session.Cancel)
			return jsonResult(map[string]any{"index": len(tabs) - 1, "count": len(tabs)}), nil
		}
	}
}

func selectNewTabTarget(targets []*target.Info, known map[target.ID]bool, openerID target.ID) *target.Info {
	var fallback *target.Info
	for _, item := range targets {
		if item.Type != "page" && item.Type != "tab" {
			continue
		}
		if known[item.TargetID] {
			continue
		}
		if openerID != "" && item.OpenerID == openerID {
			return item
		}
		if fallback == nil {
			fallback = item
		}
	}
	return fallback
}

func (n *BrowserNode) attachTabTarget(parentCtx context.Context, targetID target.ID) (Session, error) {
	tabCtx, cancel := chromedp.NewContext(parentCtx, chromedp.WithTargetID(targetID))
	if err := chromedp.Run(tabCtx, chromedp.WaitReady("body", chromedp.ByQuery)); err != nil {
		cancel()
		return Session{}, err
	}
	return Session{TabCtx: tabCtx, Cancel: cancel, TargetID: targetID}, nil
}

// openNewBrowserTab creates a real new browser tab via CDP target.CreateTarget,
// independent of createTab() which is designed for single-tab attachment only.
func (n *BrowserNode) openNewBrowserTab(existingTabCtx context.Context) (*Session, error) {
	// Step 1: Create a new CDP target (actual browser tab) using the existing browser connection.
	var newTargetID target.ID
	err := chromedp.Run(existingTabCtx, chromedp.ActionFunc(func(ctx context.Context) error {
		c := chromedp.FromContext(ctx)
		if c == nil || c.Browser == nil {
			return fmt.Errorf("browser context not available for creating new tab")
		}
		var e error
		newTargetID, e = target.CreateTarget("about:blank").
			WithBrowserContextID(c.BrowserContextID).
			Do(cdp.WithExecutor(ctx, c.Browser))
		return e
	}))
	if err != nil {
		return nil, fmt.Errorf("failed to create new browser tab: %w", err)
	}

	// Step 2: Attach to the new target using the allocator context as parent,
	// so the new tab's lifetime is independent of the existing tab.
	allocCtx := n.AllocatorCtx
	if allocCtx == nil {
		allocCtx = chrome.GlobalAllocCtx
	}
	if allocCtx == nil {
		return nil, fmt.Errorf("browser allocator context is not initialized")
	}

	session, err := n.attachTabTarget(allocCtx, newTargetID)
	if err != nil {
		return nil, fmt.Errorf("failed to attach to new browser tab: %w", err)
	}
	return &session, nil
}

func browserTargets(tabCtx context.Context) ([]*target.Info, error) {
	var targets []*target.Info
	err := chromedp.Run(tabCtx, chromedp.ActionFunc(func(ctx context.Context) error {
		c := chromedp.FromContext(ctx)
		if c == nil || c.Browser == nil {
			return chromedp.ErrInvalidContext
		}
		var err error
		targets, err = target.GetTargets().Do(cdp.WithExecutor(ctx, c.Browser))
		return err
	}))
	return targets, err
}

func knownTabTargetIDs(tabs []Session) map[target.ID]bool {
	known := make(map[target.ID]bool, len(tabs))
	for _, session := range tabs {
		if session.TargetID != "" {
			known[session.TargetID] = true
			continue
		}
		if c := chromedp.FromContext(session.TabCtx); c != nil && c.Target != nil {
			known[c.Target.TargetID] = true
		}
	}
	return known
}

func browserTabs(ctx *node.NodeContext) []Session {
	tabs, _ := ctx.Metadata["browser_tabs"].([]Session)
	return tabs
}

func setBrowserTabs(ctx *node.NodeContext, tabs []Session) {
	ctx.Metadata["browser_tabs"] = tabs
}

func setActiveBrowserTab(ctx *node.NodeContext, index int, session Session) {
	ctx.Metadata["browser_ctx"] = session.TabCtx
	ctx.Metadata["browser_cancel"] = session.Cancel
	ctx.Metadata["browser_tab_index"] = index
}

func (n *BrowserNode) switchTabByText(ctx *node.NodeContext, operation, text string) (node.NodeExecutionResult, error) {
	tabs := browserTabs(ctx)
	for i, session := range tabs {
		info := inspectTab(i, session)
		if operation == "switch_url_contains" && strings.Contains(info.URL, text) {
			setActiveBrowserTab(ctx, i, session)
			return jsonResult(info), nil
		}
		if operation == "switch_title_contains" && strings.Contains(info.Title, text) {
			setActiveBrowserTab(ctx, i, session)
			return jsonResult(info), nil
		}
	}
	return node.NodeExecutionResult{}, fmt.Errorf("no tab matched %s: %s", operation, text)
}

func closeCurrentTab(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	tabs := browserTabs(ctx)
	if len(tabs) == 0 {
		delete(ctx.Metadata, "browser_ctx")
		delete(ctx.Metadata, "browser_cancel")
		delete(ctx.Metadata, "browser_tab_index")
		return jsonResult(map[string]any{"index": -1, "count": 0}), nil
	}

	index, _ := ctx.Metadata["browser_tab_index"].(int)
	if index < 0 || index >= len(tabs) {
		index = len(tabs) - 1
	}

	tabs[index].Cancel()
	tabs = append(tabs[:index], tabs[index+1:]...)
	setBrowserTabs(ctx, tabs)

	if len(tabs) == 0 {
		delete(ctx.Metadata, "browser_ctx")
		delete(ctx.Metadata, "browser_cancel")
		delete(ctx.Metadata, "browser_tab_index")
		return jsonResult(map[string]any{"index": -1, "count": 0}), nil
	}

	if index >= len(tabs) {
		index = len(tabs) - 1
	}
	setActiveBrowserTab(ctx, index, tabs[index])
	return jsonResult(map[string]any{"index": index, "count": len(tabs)}), nil
}

func listTabs(ctx *node.NodeContext) []tabInfo {
	tabs := browserTabs(ctx)
	active, _ := ctx.Metadata["browser_tab_index"].(int)
	out := make([]tabInfo, 0, len(tabs))
	for i, session := range tabs {
		info := inspectTab(i, session)
		info.Active = i == active
		out = append(out, info)
	}
	return out
}

func inspectTab(index int, session Session) tabInfo {
	info := tabInfo{Index: index}
	checkCtx, cancel := context.WithTimeout(session.TabCtx, 2*time.Second)
	defer cancel()
	_ = chromedp.Run(checkCtx,
		chromedp.Location(&info.URL),
		chromedp.Title(&info.Title),
	)
	return info
}

var TabAction = node.Action{
	Type:         "tab",
	Label:        "Tab",
	Description:  "Create, switch, close, or inspect browser tabs",
	HasResponse:  true,
	ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	Fields: []node.NodeField{
		{Key: "operation", Type: "string", Default: "new", Label: "Operation", Options: []map[string]string{
			{"label": "New", "value": "new"},
			{"label": "Switch Index", "value": "switch_index"},
			{"label": "Switch URL Contains", "value": "switch_url_contains"},
			{"label": "Switch Title Contains", "value": "switch_title_contains"},
			{"label": "Close Current", "value": "close_current"},
			{"label": "Wait New", "value": "wait_new"},
			{"label": "List", "value": "list"},
		}},
		{Key: "index", Type: "number", Default: 0, Label: "Index"},
		{Key: "text", Type: "string", Label: "Text"},
	},
	AutoLayout: [][]node.AutoLayout{
		{
			{Key: "operation", Component: "select", Flex: 24},
		},
		{
			{Key: "index", Component: "number", Flex: 8, Options: map[string]any{
				"visible_if": map[string]any{
					"field": "operation",
					"values": []string{"switch_index"},
				},
			}},
			{Key: "text", Component: "input", Flex: 16, Options: map[string]any{
				"placeholder": "e.g. google.com",
				"visible_if": map[string]any{
					"field": "operation",
					"values": []string{"switch_url_contains", "switch_title_contains"},
				},
			}},
		},
	},
}
