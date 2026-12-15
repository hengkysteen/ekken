package chromedpnode

import (
	"context"
	"strings"
	"testing"

	"ekken/internal/features/workflow/node"
)

func TestChromedpBacklogActionsAreRegistered(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("chromedp")
	if !ok {
		t.Fatal("chromedp spec is not registered")
	}

	for _, actionType := range []string{
		"wait_for",
		"extract",
		"evaluate_js",
		"scroll",
		"select",
		"tab",
	} {
		findAction(t, spec.Actions, actionType)
	}
}

func TestSelectOptionJSSupportsLabelAndChangeEvents(t *testing.T) {
	js := buildSelectOptionJS(selectorTarget{
		Selector:     "#country",
		SelectorType: "css",
	}, "label", "Indonesia", 0)

	for _, want := range []string{
		`root.querySelector`,
		`item.label || item.textContent`,
		`el.dispatchEvent(new Event('input'`,
		`el.dispatchEvent(new Event('change'`,
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("expected select JS to contain %q, got: %s", want, js)
		}
	}
}

func TestExtractListTextJSUsesAllMatchingElements(t *testing.T) {
	js := buildExtractListTextJS(selectorTarget{
		Selector:     ".row",
		SelectorType: "css",
	})

	if !strings.Contains(js, `querySelectorAll(".row")`) {
		t.Fatalf("expected list extraction to use querySelectorAll, got: %s", js)
	}
	if !strings.Contains(js, "elements.map") {
		t.Fatalf("expected list extraction to map element text, got: %s", js)
	}
}

func TestErrorResultShape(t *testing.T) {
	n := BrowserNode{Action: node.ActionFromMap(map[string]any{
		"type":           "click",
		"selector":       "#missing",
		"selector_type":  "css",
		"frame_selector": "iframe#app",
	})}

	result := n.errorResult(&node.NodeContext{
		Metadata: map[string]any{},
	}, context.Background(), "click", assertErr("missing"))
	if result.Handle != "error" {
		t.Fatalf("Handle = %q, want error", result.Handle)
	}
	diag, ok := result.Response.(browserErrorDiagnostics)
	if !ok {
		t.Fatalf("Response = %T, want browserErrorDiagnostics", result.Response)
	}
	if diag.Action != "click" || diag.Selector != "#missing" || diag.FrameSelector != "iframe#app" {
		t.Fatalf("unexpected diagnostics: %#v", diag)
	}
}

type assertErr string

func (e assertErr) Error() string { return string(e) }
