package chrome

import (
	"testing"

	"ekken/internal/features/workflow/node"
)

func TestLaunchWindowSizeFieldsMatchRegisteredSpec(t *testing.T) {
	action := node.ActionFromMap(map[string]any{
		"type":          "launch",
		"window_width":  1366,
		"window_height": 768,
	})

	if got := node.FieldValue(action, "width"); got != nil {
		t.Fatalf("unexpected legacy width field value: %v", got)
	}
	if got := node.FieldValue(action, "height"); got != nil {
		t.Fatalf("unexpected legacy height field value: %v", got)
	}
	if got := node.FieldValue(action, "window_width"); got != 1366 {
		t.Fatalf("window_width field was not available through the registered key: %v", got)
	}
	if got := node.FieldValue(action, "window_height"); got != 768 {
		t.Fatalf("window_height field was not available through the registered key: %v", got)
	}
}

func TestLaunchWindowSizeUsesRegisteredFieldNames(t *testing.T) {
	action := node.ActionFromMap(map[string]any{
		"type":          "launch",
		"window_width":  1366,
		"window_height": 768,
	})

	width, height := launchWindowSize(action)
	if width != 1366 || height != 768 {
		t.Fatalf("expected launch size 1366x768 from registered fields, got %dx%d", width, height)
	}
}

func TestLaunchWindowSizeSupportsLegacyFieldNames(t *testing.T) {
	action := node.ActionFromMap(map[string]any{
		"type":   "launch",
		"width":  1440,
		"height": 900,
	})

	width, height := launchWindowSize(action)
	if width != 1440 || height != 900 {
		t.Fatalf("expected launch size 1440x900 from legacy fields, got %dx%d", width, height)
	}
}
