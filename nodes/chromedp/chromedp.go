package chromedpnode

import (
	"context"
	"fmt"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"
	"ekken/nodes/chrome"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

type Session struct {
	TabCtx   context.Context
	Cancel   context.CancelFunc
	TargetID target.ID
}

type BrowserNode struct {
	Action       node.Action
	Output       interface{}
	AllocatorCtx context.Context
}

type selectorTarget struct {
	Selector          string
	SelectorType      string
	QueryOptions      []chromedp.QueryOption
	FrameSelector     string
	FrameSelectorType string
	FrameNode         *cdp.Node
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "chromedp",
				Tags:        []string{"Web Automation"},
				Label:       "Chromedp",
				Icon:        "https://www.svgrepo.com/show/522006/browser.svg",
				Description: "Navigate, click, screenshot from a Chrome tab.",
				DependsOn: []node.DependsOn{
					{Node: "google_chrome", Action: "launch"},
				},
			},

			DefaultAction: "navigate",
			Actions: []node.Action{
				NavigateAction,
				WaitForAction,
				ClickAction,
				ScreenshotAction,
				ExtractAction,
				EvaluateJSAction,
				ScrollAction,
				SelectAction,
				TabAction,
				InputAction,
			},
			GlobalFields: []node.NodeField{
				{Key: "timeout", Type: "number", Default: 60, Label: "Timeout (sec)"},
				{Key: "retry_count", Type: "number", Default: 0, Label: "Retry Count"},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &BrowserNode{Action: action}
		},
	})
}

func (n *BrowserNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	// Proactive check: If workflow is already stopped, return immediately
	if err := ctx.Context.Err(); err != nil {
		return node.NodeExecutionResult{}, err
	}

	action := n.Action.Type
	if action == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("action is required")
	}
	logger.DevPrintf("[Browser] Starting Execute: %s\n", action)

	tabCtx, err := n.getOrCreateTab(ctx)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	n.setupDiagnostics(ctx, tabCtx)

	timeoutSec := 60.0
	if t, ok := node.FieldValue(n.Action, "timeout").(float64); ok && t > 0 {
		timeoutSec = t
	}

	// Link engine context (ctx.Context) with tab context (tabCtx)
	// This ensures the action stops immediately if the workflow is stopped by the user.
	runCtx, runCancel := context.WithCancel(tabCtx)
	go func() {
		select {
		case <-ctx.Context.Done():
			runCancel()
		case <-runCtx.Done():
		}
	}()
	defer runCancel()

	timeoutCtx, cancel := context.WithTimeout(runCtx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	result, err := n.runAction(ctx, timeoutCtx, action)
	if err != nil {
		return n.errorResult(ctx, tabCtx, action, err), err
	}
	return result, nil
}

// GetOrCreateTab returns an existing healthy browser tab from ctx.Metadata or creates a new one.
func GetOrCreateTab(ctx *node.NodeContext) (context.Context, error) {
	return (&BrowserNode{}).getOrCreateTab(ctx)
}

func (n *BrowserNode) getOrCreateTab(ctx *node.NodeContext) (context.Context, error) {
	rawCtx, exists := ctx.Metadata["browser_ctx"]
	var tabCtx context.Context
	if exists {
		tabCtx, _ = rawCtx.(context.Context)
	}
	rawCancel := ctx.Metadata["browser_cancel"]
	var cancelFunc context.CancelFunc
	if rawCancel != nil {
		cancelFunc, _ = rawCancel.(context.CancelFunc)
	}

	if tabCtx != nil && n.isTabHealthy(tabCtx) {
		logger.DevPrintf("[Browser] Reusing existing healthy tab\n")
		if _, ok := ctx.Metadata["browser_tabs"].([]Session); !ok {
			ctx.Metadata["browser_tabs"] = []Session{{TabCtx: tabCtx, Cancel: cancelFunc, TargetID: contextTargetID(tabCtx)}}
			ctx.Metadata["browser_tab_index"] = 0
		}
		return tabCtx, nil
	}

	if cancelFunc != nil {
		logger.DevPrintf("[Browser] Tab unhealthy, cleaning up old session...\n")
		cancelFunc()
		delete(ctx.Metadata, "browser_ctx")
		delete(ctx.Metadata, "browser_cancel")
	}

	logger.DevPrintf("[Browser] Creating new tab\n")
	session, err := n.createTab()
	if err != nil {
		return nil, err
	}
	ctx.Metadata["browser_ctx"] = session.TabCtx
	ctx.Metadata["browser_cancel"] = session.Cancel
	ctx.Metadata["browser_tabs"] = []Session{*session}
	ctx.Metadata["browser_tab_index"] = 0
	ctx.OnCleanup = append(ctx.OnCleanup, session.Cancel)
	return session.TabCtx, nil
}

func (n *BrowserNode) isTabHealthy(tabCtx context.Context) bool {
	checkCtx, cancel := context.WithTimeout(tabCtx, 3*time.Second)
	defer cancel()
	var url string
	err := chromedp.Run(checkCtx, chromedp.Location(&url))
	return err == nil
}

func (n *BrowserNode) createTab() (*Session, error) {
	// Use AllocatorCtx when present, otherwise fall back to GlobalAllocCtx.
	allocCtx := n.AllocatorCtx
	if allocCtx == nil {
		allocCtx = chrome.GlobalAllocCtx
	}

	if err := chrome.EnsureBrowser(allocCtx, false); err != nil {
		return nil, fmt.Errorf("failed to ensure browser: %w", err)
	}

	// Check again after EnsureBrowser because GlobalAllocCtx may be initialized there.
	if allocCtx == nil {
		allocCtx = chrome.GlobalAllocCtx
	}

	if allocCtx == nil {
		return nil, fmt.Errorf("browser allocator context is not initialized")
	}

	tabCtx, cancel := chromedp.NewContext(allocCtx)
	err := chromedp.Run(tabCtx, chromedp.ActionFunc(func(ctx context.Context) error {
		if tid := contextTargetID(ctx); tid != "" {
			if err := target.ActivateTarget(tid).Do(ctx); err != nil {
				return err
			}
		}
		return page.BringToFront().Do(ctx)
	}))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to init tab: %w", err)
	}
	return &Session{
		TabCtx:   tabCtx,
		Cancel:   cancel,
		TargetID: contextTargetID(tabCtx),
	}, nil
}

func contextTargetID(ctx context.Context) target.ID {
	if c := chromedp.FromContext(ctx); c != nil && c.Target != nil {
		return c.Target.TargetID
	}
	return ""
}

func (n *BrowserNode) runAction(ctx *node.NodeContext, tabCtx context.Context, action string) (node.NodeExecutionResult, error) {
	switch action {
	case "navigate":
		return n.navigate(ctx, tabCtx)
	case "wait_for":
		return n.waitFor(ctx, tabCtx)
	case "click":
		return n.click(ctx, tabCtx)
	case "screenshot":
		return n.screenshot(ctx, tabCtx)
	case "extract":
		return n.extract(ctx, tabCtx)
	case "evaluate_js":
		return n.evaluateJS(ctx, tabCtx)
	case "scroll":
		return n.scroll(ctx, tabCtx)
	case "select":
		return n.selectOption(ctx, tabCtx)
	case "tab":
		return n.tab(ctx, tabCtx)
	case "input":
		return n.input(ctx, tabCtx)
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown action: %s", action)
	}
}

// getSelector is a helper to commonize selector parsing across actions.
func (n *BrowserNode) getSelector(ctx *node.NodeContext) (string, chromedp.QueryOption, error) {
	target, err := n.getSelectorTarget(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	return target.Selector, target.QueryOptions[0], nil
}

func (n *BrowserNode) getSelectorTarget(ctx *node.NodeContext, tabCtx context.Context) (selectorTarget, error) {
	selectorRaw, _ := node.FieldValue(n.Action, "selector").(string)
	selector := node.ParseTemplate(selectorRaw, ctx.Variables)
	if selector == "" {
		return selectorTarget{}, fmt.Errorf("selector is required")
	}

	selectorType, _ := node.FieldValue(n.Action, "selector_type").(string)
	queryOpt := chromedp.ByQuery
	if selectorType == "xpath" {
		queryOpt = chromedp.BySearch
	}

	target := selectorTarget{
		Selector:     selector,
		SelectorType: selectorType,
		QueryOptions: []chromedp.QueryOption{queryOpt},
	}

	frameSelectorRaw, _ := node.FieldValue(n.Action, "frame_selector").(string)
	frameSelector := node.ParseTemplate(frameSelectorRaw, ctx.Variables)
	if frameSelector == "" {
		return target, nil
	}
	if selectorType == "xpath" {
		return selectorTarget{}, fmt.Errorf("frame_selector currently supports CSS target selector only; got selector_type=xpath")
	}
	if tabCtx == nil {
		return selectorTarget{}, fmt.Errorf("tab context is required for frame_selector")
	}

	frameSelectorType, _ := node.FieldValue(n.Action, "frame_selector_type").(string)
	frameQueryOpt := chromedp.ByQuery
	if frameSelectorType == "xpath" {
		frameQueryOpt = chromedp.BySearch
	}

	var frameNodes []*cdp.Node
	if err := chromedp.Run(tabCtx, chromedp.Nodes(frameSelector, &frameNodes, frameQueryOpt)); err != nil {
		return selectorTarget{}, fmt.Errorf("failed to find frame_selector %q: %w", frameSelector, err)
	}
	if len(frameNodes) == 0 {
		return selectorTarget{}, fmt.Errorf("frame_selector matched no iframe: %s", frameSelector)
	}

	target.FrameSelector = frameSelector
	target.FrameSelectorType = frameSelectorType
	target.FrameNode = frameNodes[0]
	target.QueryOptions = append(target.QueryOptions, chromedp.FromNode(frameNodes[0]))
	return target, nil
}

func (target selectorTarget) allQueryOptions() []chromedp.QueryOption {
	opts := append([]chromedp.QueryOption{}, target.QueryOptions...)
	if target.SelectorType != "xpath" && len(opts) > 0 {
		opts[0] = chromedp.ByQueryAll
	}
	return opts
}
