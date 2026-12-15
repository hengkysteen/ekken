package chromedpnode

import (
	"strings"
	"testing"
)

func TestBuildClearValueJSSupportsXPathSelector(t *testing.T) {
	js := buildClearValueJS(selectorTarget{
		Selector:     `//*[@id="name"]`,
		SelectorType: "xpath",
	})

	if !strings.Contains(js, ".evaluate(") {
		t.Fatalf("expected xpath clear script to use XPath evaluate, got: %s", js)
	}
	if strings.Contains(js, "document.querySelector") {
		t.Fatalf("xpath clear script must not use document.querySelector, got: %s", js)
	}
}

func TestBuildClearValueJSSupportsCSSSelector(t *testing.T) {
	js := buildClearValueJS(selectorTarget{
		Selector:     `#name`,
		SelectorType: "css",
	})

	if !strings.Contains(js, "root.querySelector") {
		t.Fatalf("expected css clear script to query from active root, got: %s", js)
	}
	if !strings.Contains(js, "el.value = '';") {
		t.Fatalf("expected clear script to clear element value, got: %s", js)
	}
}

func TestBuildClearValueJSSupportsFrameSelector(t *testing.T) {
	js := buildClearValueJS(selectorTarget{
		Selector:          `#name`,
		SelectorType:      "css",
		FrameSelector:     `iframe#profile`,
		FrameSelectorType: "css",
	})

	if !strings.Contains(js, `document.querySelector("iframe#profile")`) {
		t.Fatalf("expected clear script to query frame selector, got: %s", js)
	}
	if !strings.Contains(js, "frameEl.contentDocument") {
		t.Fatalf("expected clear script to use iframe contentDocument, got: %s", js)
	}
	if !strings.Contains(js, "root.querySelector(sel)") {
		t.Fatalf("expected clear script to query target selector inside frame root, got: %s", js)
	}
}
