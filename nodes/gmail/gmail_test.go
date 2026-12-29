package gmail

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestNodeRegistered(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("chromedp_gmail")
	if !ok {
		t.Fatal("expected chromedp_gmail to be registered")
	}
	if spec.DefaultAction != "login" {
		t.Fatalf("expected default action login, got %q", spec.DefaultAction)
	}
	if len(spec.Actions) != 3 ||
		spec.Actions[0].Type != "login" ||
		spec.Actions[1].Type != "read_inbox" ||
		spec.Actions[2].Type != "logout" {
		t.Fatalf("expected login, read_inbox, and logout actions, got %+v", spec.Actions)
	}
	if len(spec.DependsOn) != 1 || spec.DependsOn[0].Node != "google_chrome" || spec.DependsOn[0].Action != "launch" {
		t.Fatalf("unexpected DependsOn: %+v", spec.DependsOn)
	}
	if len(spec.OutputHandles) != 2 || spec.OutputHandles[0] != "success" || spec.OutputHandles[1] != "error" {
		t.Fatalf("unexpected OutputHandles: %+v", spec.OutputHandles)
	}
	exec := node.GlobalRegistry.GetExecutor("chromedp_gmail", node.Action{Type: "logout"})
	if exec == nil {
		t.Fatal("expected executor factory to return non-nil executor")
	}
}

func TestGetTimeout(t *testing.T) {
	tests := []struct {
		name   string
		fields []node.NodeField
		want   time.Duration
	}{
		{"default", nil, 60 * time.Second},
		{"float64 positive", []node.NodeField{{Key: "timeout", Value: float64(45)}}, 45 * time.Second},
		{"int positive", []node.NodeField{{Key: "timeout", Value: 90}}, 90 * time.Second},
		{"zero uses default", []node.NodeField{{Key: "timeout", Value: float64(0)}}, 60 * time.Second},
		{"negative uses default", []node.NodeField{{Key: "timeout", Value: -5}}, 60 * time.Second},
		{"wrong type uses default", []node.NodeField{{Key: "timeout", Value: "30"}}, 60 * time.Second},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n := &GmailNode{Action: node.Action{Fields: tc.fields}}
			if got := n.getTimeout(); got != tc.want {
				t.Fatalf("getTimeout() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsStopped(t *testing.T) {
	if isStopped(nil) {
		t.Fatal("expected nil context not to be stopped")
	}
	if isStopped(&node.NodeContext{}) {
		t.Fatal("expected nil Stop channel not to be stopped")
	}

	stop := make(chan struct{})
	ctx := &node.NodeContext{Stop: stop}
	if isStopped(ctx) {
		t.Fatal("expected open Stop channel not to be stopped")
	}

	close(stop)
	if !isStopped(ctx) {
		t.Fatal("expected closed Stop channel to be stopped")
	}
}

func TestLinkStopContext(t *testing.T) {
	t.Run("cancels on Stop channel", func(t *testing.T) {
		stop := make(chan struct{})
		runCtx, cancel := linkStopContext(context.Background(), &node.NodeContext{Stop: stop})
		defer cancel()

		close(stop)
		select {
		case <-runCtx.Done():
		case <-time.After(time.Second):
			t.Fatal("expected runCtx to be canceled when Stop closes")
		}
	})

	t.Run("cancels on engine context", func(t *testing.T) {
		engCtx, engCancel := context.WithCancel(context.Background())
		runCtx, cancel := linkStopContext(context.Background(), &node.NodeContext{Context: engCtx})
		defer cancel()

		engCancel()
		select {
		case <-runCtx.Done():
		case <-time.After(time.Second):
			t.Fatal("expected runCtx to be canceled when engine context cancels")
		}
	})
}

func TestSleepCtx(t *testing.T) {
	if err := sleepCtx(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepCtx(ctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestExecuteStoppedOrCanceled(t *testing.T) {
	n := &GmailNode{Action: node.Action{Type: "login"}}

	stop := make(chan struct{})
	close(stop)
	if _, err := n.Execute(&node.NodeContext{Stop: stop}); !errors.Is(err, node.ErrNodeStopped) {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := n.Execute(&node.NodeContext{Context: ctx}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestGmailSuccessResult(t *testing.T) {
	res := gmailSuccessResult("logged_in", "user@gmail.com")
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}
	if res.Type == nil || res.Type.Mime != "application/json" || res.Type.Charset != "utf-8" {
		t.Fatalf("unexpected response type: %+v", res.Type)
	}
	resp, ok := res.Response.(map[string]any)
	if !ok {
		t.Fatalf("expected map response, got %T", res.Response)
	}
	if resp["status"] != "logged_in" || resp["email"] != "user@gmail.com" {
		t.Fatalf("unexpected response map: %+v", resp)
	}
}

func TestGmailURLClassifiers(t *testing.T) {
	if !isGmailInboxURL("https://mail.google.com/mail/u/0/#inbox") {
		t.Fatal("expected mail.google.com URL to be recognized as inbox")
	}
	if isGmailInboxURL("https://accounts.google.com/") {
		t.Fatal("expected non-mail URL not to be recognized as inbox")
	}
	if !isGoogleAccountsURL("https://accounts.google.com/signin") {
		t.Fatal("expected accounts.google.com URL to be recognized")
	}
	if isGoogleAccountsURL("https://mail.google.com/mail/u/0/#inbox") {
		t.Fatal("expected mail.google.com not to be recognized as accounts URL")
	}

	if !isBenignInterstitialURL("https://gds.google.com/web/chip") {
		t.Fatal("expected gds.google.com to be benign interstitial")
	}
	if !isBenignInterstitialURL("https://myaccount.google.com/interstitials") {
		t.Fatal("expected myaccount.google.com to be benign interstitial")
	}
	if !isBenignInterstitialURL("https://accounts.google.com/speedbump/passkey") {
		t.Fatal("expected speedbump to be benign interstitial")
	}
	if isBenignInterstitialURL("https://mail.google.com/mail/u/0/#inbox") {
		t.Fatal("expected inbox not to be benign interstitial")
	}

	if !isChallengeURL("https://accounts.google.com/signin/v2/challenge/ipp") {
		t.Fatal("expected non-pwd challenge URL to return true")
	}
	if isChallengeURL("https://accounts.google.com/v3/signin/challenge/pwd") {
		t.Fatal("expected challenge/pwd URL to return false")
	}
}

func TestBuildGmailInboxURL(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		onlyUnread bool
		want       string
	}{
		{"empty query stays on inbox", "", false, "https://mail.google.com/mail/u/0/#inbox"},
		{"empty query with unread stays on inbox", "   ", true, "https://mail.google.com/mail/u/0/#inbox"},
		{"search query without unread", "from:alice@example.com", false, "https://mail.google.com/mail/u/0/#search/from:alice@example.com"},
		{"search query adds is:unread", "has:attachment", true, "https://mail.google.com/mail/u/0/#search/is:unread%20has:attachment"},
		{"search query avoids duplicate is:unread", "IS:UNREAD invoice", true, "https://mail.google.com/mail/u/0/#search/IS:UNREAD%20invoice"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildGmailInboxURL(tc.query, tc.onlyUnread); got != tc.want {
				t.Fatalf("buildGmailInboxURL(%q, %v) = %q, want %q", tc.query, tc.onlyUnread, got, tc.want)
			}
		})
	}
}

func TestParseCSVLower(t *testing.T) {
	if got := parseCSVLower("   "); got != nil {
		t.Fatalf("expected nil for blank input, got %+v", got)
	}
	got := parseCSVLower(" Alice@Gmail.com , , @Bank.COM ")
	if len(got) != 2 || got[0] != "alice@gmail.com" || got[1] != "@bank.com" {
		t.Fatalf("unexpected parseCSVLower result: %+v", got)
	}
}

func TestMatchesGmailFromFilter(t *testing.T) {
	item := GmailItem{
		FromName:    "Bank Notification",
		FromAddress: "alerts@bank.example",
	}
	if !matchesGmailFromFilter(item, nil) {
		t.Fatal("expected empty filter to match")
	}
	if !matchesGmailFromFilter(item, []string{"@bank.example"}) {
		t.Fatal("expected address substring filter to match")
	}
	if !matchesGmailFromFilter(item, []string{"notification"}) {
		t.Fatal("expected name substring filter to match")
	}
	if matchesGmailFromFilter(item, []string{"other@example.com"}) {
		t.Fatal("expected non-matching filter to return false")
	}
}

func TestGetOrInitSeenThreads(t *testing.T) {
	if got := getOrInitSeenThreads(nil); len(got) != 0 {
		t.Fatalf("expected empty map for nil ctx, got %+v", got)
	}
	if got := getOrInitSeenThreads(&node.NodeContext{}); len(got) != 0 {
		t.Fatalf("expected empty map for nil metadata, got %+v", got)
	}

	ctx := &node.NodeContext{Metadata: map[string]any{}}
	seen1 := getOrInitSeenThreads(ctx)
	seen1["t1"] = true

	seen2 := getOrInitSeenThreads(ctx)
	if !seen2["t1"] {
		t.Fatal("expected existing seen map to be reused")
	}
}

func TestIntFieldValue(t *testing.T) {
	tests := []struct {
		name     string
		val      any
		fallback int
		want     int
	}{
		{"int", 5, 10, 5},
		{"int64", int64(7), 10, 7},
		{"float64", float64(12.9), 10, 12},
		{"float32", float32(3.5), 10, 3},
		{"fallback", "bad", 10, 10},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			action := node.Action{Fields: []node.NodeField{{Key: "limit", Value: tc.val}}}
			if got := intFieldValue(action, "limit", tc.fallback); got != tc.want {
				t.Fatalf("intFieldValue() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestLoginRequiresEmailAndPassword(t *testing.T) {
	n := &GmailNode{
		Action: node.Action{
			Type: "login",
			Fields: []node.NodeField{
				{Key: "email", Value: "   "},
				{Key: "password", Value: "secret"},
			},
		},
	}
	_, err := n.login(context.Background(), &node.NodeContext{Variables: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "email and password are required") {
		t.Fatalf("expected missing credentials error, got %v", err)
	}
}

func TestReadInboxInvalidSubjectRegex(t *testing.T) {
	n := &GmailNode{
		Action: node.Action{
			Type: "read_inbox",
			Fields: []node.NodeField{
				{Key: "subject_pattern", Value: "[invalid"},
			},
		},
	}
	_, err := n.readInbox(context.Background(), &node.NodeContext{Variables: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "invalid subject_pattern regex") {
		t.Fatalf("expected invalid regex error, got %v", err)
	}
}
