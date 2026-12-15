package chromedpnode

import (
	"context"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

type diagnosticEvents struct {
	mu      sync.Mutex
	console []string
	network []string
}

type browserErrorDiagnostics struct {
	Action        string   `json:"action"`
	Error         string   `json:"error"`
	CurrentURL    string   `json:"current_url,omitempty"`
	Selector      string   `json:"selector,omitempty"`
	SelectorType  string   `json:"selector_type,omitempty"`
	FrameSelector string   `json:"frame_selector,omitempty"`
	DOMSnippet    string   `json:"dom_snippet,omitempty"`
	ConsoleErrors []string `json:"console_errors,omitempty"`
	NetworkErrors []string `json:"network_errors,omitempty"`
	Screenshot    string   `json:"screenshot_base64,omitempty"`
}

func (n *BrowserNode) setupDiagnostics(ctx *node.NodeContext, tabCtx context.Context) {
	events, _ := ctx.Metadata["browser_diag_events"].(*diagnosticEvents)
	if events == nil {
		events = &diagnosticEvents{}
		ctx.Metadata["browser_diag_events"] = events
	}

	if current, ok := ctx.Metadata["browser_diag_ctx"].(context.Context); ok && current == tabCtx {
		return
	}
	ctx.Metadata["browser_diag_ctx"] = tabCtx

	chromedp.ListenTarget(tabCtx, func(ev any) {
		events.mu.Lock()
		defer events.mu.Unlock()

		switch e := ev.(type) {
		case *runtime.EventExceptionThrown:
			events.console = appendLimited(events.console, e.ExceptionDetails.Text)
		case *runtime.EventConsoleAPICalled:
			if e.Type == "error" {
				events.console = appendLimited(events.console, "console.error")
			}
		case *network.EventLoadingFailed:
			events.network = appendLimited(events.network, fmt.Sprintf("%s: %s", e.RequestID, e.ErrorText))
		}
	})
	_ = chromedp.Run(tabCtx, runtime.Enable(), network.Enable())
}

func (n *BrowserNode) errorResult(ctx *node.NodeContext, tabCtx context.Context, action string, cause error) node.NodeExecutionResult {
	diag := browserErrorDiagnostics{
		Action:        action,
		Error:         cause.Error(),
		Selector:      stringField(n.Action, "selector"),
		SelectorType:  stringField(n.Action, "selector_type"),
		FrameSelector: stringField(n.Action, "frame_selector"),
	}
	if events, _ := ctx.Metadata["browser_diag_events"].(*diagnosticEvents); events != nil {
		events.mu.Lock()
		diag.ConsoleErrors = append([]string{}, events.console...)
		diag.NetworkErrors = append([]string{}, events.network...)
		events.mu.Unlock()
	}

	diagCtx, cancel := context.WithTimeout(tabCtx, 2*time.Second)
	defer cancel()

	_ = chromedp.Run(diagCtx, chromedp.Location(&diag.CurrentURL))
	if diag.Selector != "" {
		target := selectorTarget{
			Selector:          diag.Selector,
			SelectorType:      diag.SelectorType,
			FrameSelector:     diag.FrameSelector,
			FrameSelectorType: stringField(n.Action, "frame_selector_type"),
		}
		if target.SelectorType == "" {
			target.SelectorType = "css"
		}
		if target.FrameSelectorType == "" {
			target.FrameSelectorType = "css"
		}
		_ = chromedp.Run(diagCtx, chromedp.Evaluate(buildScopedJS(target, `
			var html = el.outerHTML || '';
			return html.slice(0, 1200);
		`), &diag.DOMSnippet))
	}

	var buf []byte
	if err := chromedp.Run(diagCtx, chromedp.CaptureScreenshot(&buf)); err == nil && len(buf) > 0 {
		diag.Screenshot = base64.StdEncoding.EncodeToString(buf)
	}

	return node.NodeExecutionResult{
		Handle:   "error",
		Response: diag,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}
}

func appendLimited(values []string, value string) []string {
	if value == "" {
		return values
	}
	const max = 20
	values = append(values, value)
	if len(values) > max {
		return values[len(values)-max:]
	}
	return values
}
