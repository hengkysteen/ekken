package chromedpnode

import (
	"strings"
	"testing"

	"ekken/internal/features/workflow/node"
)

func TestChromedpSelectorActionsExposeFrameSelectorFields(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("chromedp")
	if !ok {
		t.Fatal("chromedp spec is not registered")
	}

	for _, actionType := range []string{"click", "input"} {
		action := findAction(t, spec.Actions, actionType)

		if !hasField(action, "frame_selector") {
			t.Fatalf("%s action must expose frame_selector field", actionType)
		}
		if !hasField(action, "frame_selector_type") {
			t.Fatalf("%s action must expose frame_selector_type field", actionType)
		}
	}
}

func TestGetSelectorTargetRejectsXPathTargetWithFrameSelector(t *testing.T) {
	n := BrowserNode{Action: node.ActionFromMap(map[string]any{
		"selector":            `//*[@id="name"]`,
		"selector_type":       "xpath",
		"frame_selector":      "iframe#profile",
		"frame_selector_type": "css",
	})}

	_, err := n.getSelectorTarget(&node.NodeContext{
		Variables: map[string]any{},
	}, nil)
	if err == nil {
		t.Fatal("expected xpath target selector with frame_selector to return an error")
	}
	if !strings.Contains(err.Error(), "supports CSS target selector only") {
		t.Fatalf("expected explicit CSS target selector error, got: %v", err)
	}
}

func findAction(t *testing.T, actions []node.Action, actionType string) node.Action {
	t.Helper()
	for _, action := range actions {
		if action.Type == actionType {
			return action
		}
	}
	t.Fatalf("action %q not found", actionType)
	return node.Action{}
}

func hasField(action node.Action, key string) bool {
	for _, field := range action.Fields {
		if field.Key == key {
			return true
		}
	}
	return false
}
