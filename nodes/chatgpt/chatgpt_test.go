package chatgpt

import (
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestNodeRegistered(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("chromedp_chatgpt")
	if !ok {
		t.Fatalf("expected chromedp_chatgpt to be registered")
	}
	if spec.DefaultAction != "send_prompt" {
		t.Fatalf("expected default action send_prompt, got %q", spec.DefaultAction)
	}
	if len(spec.Actions) != 3 || spec.Actions[0].Type != "login" || spec.Actions[1].Type != "send_prompt" ||
		spec.Actions[2].Type != "logout" {
		t.Fatalf("expected login, send_prompt, and logout actions")
	}
}

func TestGetTimeout(t *testing.T) {
	n := &ChatGPTNode{Action: node.Action{}}
	if got := n.getTimeout(); got != 120*time.Second {
		t.Fatalf("expected default timeout 120s, got %v", got)
	}

	n.Action.Fields = []node.NodeField{{Key: "timeout", Value: float64(45)}}
	if got := n.getTimeout(); got != 45*time.Second {
		t.Fatalf("expected 45s timeout, got %v", got)
	}
}

func TestIsChatGPTURLAndNormalize(t *testing.T) {
	if !isChatGPTURL("https://chatgpt.com/c/123") {
		t.Fatalf("expected chatgpt.com URL to be valid")
	}
	if !isChatGPTURL("https://chat.openai.com/") {
		t.Fatalf("expected chat.openai.com URL to be valid")
	}
	if isChatGPTURL("https://example.com") {
		t.Fatalf("expected example.com URL to be invalid")
	}

	normalized, err := normalizeTargetURL(" https://chatgpt.com/c/abc ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if normalized != "https://chatgpt.com/c/abc" {
		t.Fatalf("unexpected normalized URL: %q", normalized)
	}

	if _, err := normalizeTargetURL("https://google.com"); err == nil {
		t.Fatalf("expected error for non-ChatGPT URL")
	}
}

func TestValidateInteractiveState(t *testing.T) {
	if err := validateInteractiveState(pageState{HasPromptInput: true}); err != nil {
		t.Fatalf("unexpected error for ready state: %v", err)
	}
	if err := validateInteractiveState(pageState{HasChallenge: true}); err == nil {
		t.Fatalf("expected error for challenge state")
	}
	if err := validateInteractiveState(pageState{NeedsLogin: true}); err == nil {
		t.Fatalf("expected error for needs_login state")
	}
}

func TestNavigationTarget(t *testing.T) {
	const current = "https://chatgpt.com/c/current"
	const other = "https://chatgpt.com/c/other"
	for _, test := range []struct {
		name    string
		current string
		newChat bool
		url     string
		want    string
	}{
		{"new without URL", current, true, "", chatGPTBaseURL},
		{"new with URL", current, true, other, chatGPTBaseURL},
		{"continue active chat", current, false, "", ""},
		{"continue specified chat", current, false, other, other},
		{"reuse matching tab", current, false, current + "/", ""},
		{"open ChatGPT from another site", "https://example.com/", false, "", chatGPTBaseURL},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := navigationTarget(test.current, test.newChat, test.url)
			if err != nil || got != test.want {
				t.Fatalf("navigationTarget = %q, %v; want %q", got, err, test.want)
			}
		})
	}
	if _, err := navigationTarget(current, false, "https://chatgpt.com.example.com/"); err == nil {
		t.Fatal("navigationTarget accepted a non-ChatGPT host")
	}
}

func TestHasNewTurn(t *testing.T) {
	for _, test := range []struct {
		name         string
		count        int
		id           string
		initialCount int
		initialID    string
		want         bool
	}{
		{"same turn with more rendered elements", 3, "a2", 2, "a2", false},
		{"new turn with unchanged count", 2, "a3", 2, "a2", true},
		{"new turn without IDs", 3, "", 2, "", true},
		{"same count without IDs", 2, "", 2, "", false},
		{"no turn", 0, "", 2, "a2", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := hasNewTurn(test.count, test.id, test.initialCount, test.initialID); got != test.want {
				t.Errorf("hasNewTurn = %v, want %v", got, test.want)
			}
		})
	}
}

func TestReusableConversationURL(t *testing.T) {
	if got := reusableConversationURL("https://chatgpt.com/c/local-chatgpt%3Atemporary"); got != "" {
		t.Fatalf("provisional conversation URL returned as reusable: %q", got)
	}
	const persisted = "https://chatgpt.com/c/actual-conversation"
	if got := reusableConversationURL(persisted); got != persisted {
		t.Fatalf("persistent conversation URL = %q, want %q", got, persisted)
	}
}

func TestIsCompletedReply(t *testing.T) {
	for _, test := range []struct {
		name  string
		state pageState
		user  bool
		new   bool
		want  bool
	}{
		{"older user marker remained visible", pageState{LastResponse: "new reply"}, false, true, true},
		{"assistant precedes new user turn", pageState{LastResponse: "old reply"}, true, true, false},
		{"previous response changed", pageState{LastResponse: "old reply updated"}, false, false, false},
		{"scoped copy with stale stop button", pageState{LastResponse: "new reply", IsGenerating: true, HasCopy: true}, false, true, true},
		{"still streaming", pageState{LastResponse: "partial reply", IsGenerating: true}, false, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := isCompletedReply(test.state, test.user, test.new); got != test.want {
				t.Fatalf("isCompletedReply = %v, want %v", got, test.want)
			}
		})
	}
}
