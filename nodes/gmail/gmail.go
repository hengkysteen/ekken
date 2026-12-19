package gmail

import (
	"context"
	"fmt"
	"time"

	"ekken/internal/features/workflow/node"
	chromedpnode "ekken/nodes/chromedp"
)

type GmailNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "chromedp_gmail",
				Tags:        []string{"Web Automation"},
				Label:       "Gmail",
				Icon:        "https://www.svgrepo.com/show/504392/gmail.svg",
				Description: "Chromedp prebuilt node for Gmail automation.",
				DependsOn: []node.DependsOn{
					{Node: "google_chrome", Action: "launch"},
				},
			},
			DefaultAction: "login",
			Actions: []node.Action{
				{
					Type:         "login",
					Label:        "Login (Semantic)",
					Description:  "Authenticate to Gmail using Accessibility Tree",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "email", Type: "string", Required: true, Label: "Email"},
						{Key: "password", Type: "string", Required: true, Label: "Password"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "email", Component: "input", Flex: 24, Options: map[string]any{"placeholder": "user@gmail.com"}},
						},
						{
							{
								Key:       "password",
								Component: "input",
								Flex:      24,
								Options: map[string]any{
									"credential_picker": true,
									"show_password":     true,
									"placeholder":       "{{ cred.GMAIL_PASSWORD }}",
									"helper":            "Select from Credentials or use {{ cred.* }}",
								},
							},
						},
					},
				},
				{
					Type:         "read_inbox",
					Label:        "Read Inbox",
					Description:  "Pull emails from Gmail inbox or search query in the active browser tab",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "from_filter", Type: "string", Required: false, Label: "From Filter", Default: ""},
						{Key: "subject_pattern", Type: "string", Required: false, Label: "Subject Pattern (Regex)", Default: ""},
						{Key: "query", Type: "string", Required: false, Label: "Gmail Search Query", Default: ""},
						{Key: "limit", Type: "number", Required: false, Label: "Limit", Default: 10},
						{Key: "only_unread", Type: "boolean", Required: false, Label: "Only Unread", Default: false},
						{Key: "include_body", Type: "boolean", Required: false, Label: "Include Full Body", Default: true},
						{Key: "wait_for_new", Type: "boolean", Required: false, Label: "Wait for New Email", Default: false},
						{Key: "poll_interval", Type: "number", Required: false, Label: "Poll Interval (sec)", Default: 15},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{
								Key:       "from_filter",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"placeholder": "alice@gmail.com, @bank.com",
									"helper":      "Optional comma-separated sender name/email filter",
								},
							},
							{
								Key:       "subject_pattern",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"placeholder": "e.g. (?i)invoice|otp",
								},
							},
						},
						{
							{
								Key:       "query",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder": "Optional Gmail search (e.g. newer_than:1d has:attachment)",
								},
							},
							{
								Key:       "limit",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min": 1,
									"max": 50,
								},
							},
						},
						{
							{
								Key:       "only_unread",
								Component: "switch",
								Flex:      12,
								Options: map[string]any{
									"helper": "Only pull unread emails",
								},
							},
							{
								Key:       "include_body",
								Component: "switch",
								Flex:      12,
								Options: map[string]any{
									"helper": "Open each matched email to extract full text body",
								},
							},
						},
						{
							{
								Key:       "wait_for_new",
								Component: "switch",
								Flex:      12,
								Options: map[string]any{
									"helper": "Keep polling until at least 1 new matching email arrives",
								},
							},
							{
								Key:       "poll_interval",
								Component: "number",
								Flex:      12,
								Options: map[string]any{
									"min": 3,
									"max": 3600,
									"visible_if": map[string]any{
										"field":  "wait_for_new",
										"values": []any{true},
									},
								},
							},
						},
					},
				},
				{
					Type:         "logout",
					Label:        "Logout",
					Description:  "Sign out of the active Gmail session",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "clear_cookies", Type: "boolean", Default: false, Label: "Clear Browser Cookies"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{
								Key:       "clear_cookies",
								Component: "switch",
								Flex:      24,
								Options: map[string]any{
									"helper": "Also clear all browser cookies after sign-out",
								},
							},
						},
					},
				},
			},
			GlobalFields: []node.NodeField{
				{Key: "timeout", Type: "number", Default: 60, Label: "Timeout (sec)"},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &GmailNode{Action: action}
		},
	})
}

func (n *GmailNode) getTimeout() time.Duration {
	timeoutSec := 60.0
	switch v := node.FieldValue(n.Action, "timeout").(type) {
	case float64:
		if v > 0 {
			timeoutSec = v
		}
	case int:
		if v > 0 {
			timeoutSec = float64(v)
		}
	}
	return time.Duration(timeoutSec) * time.Second
}

func (n *GmailNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	if ctx.Context != nil {
		if err := ctx.Context.Err(); err != nil {
			return node.NodeExecutionResult{}, err
		}
	}

	tabCtx, err := chromedpnode.GetOrCreateTab(ctx)
	if err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to get or create browser tab: %w", err)
	}

	runCtx, runCancel := linkStopContext(tabCtx, ctx)
	defer runCancel()

	navCtx, navCancel := context.WithTimeout(runCtx, n.getTimeout())
	defer navCancel()

	action := n.Action.Type
	if action == "" {
		action = "login"
	}

	var res node.NodeExecutionResult
	switch action {
	case "login":
		res, err = n.login(navCtx, ctx)
	case "read_inbox":
		res, err = n.readInbox(runCtx, ctx)
	case "logout":
		res, err = n.logout(navCtx)
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown gmail action: %s", action)
	}

	if err != nil && isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	return res, err
}

func isStopped(ctx *node.NodeContext) bool {
	if ctx == nil || ctx.Stop == nil {
		return false
	}
	select {
	case <-ctx.Stop:
		return true
	default:
		return false
	}
}

func linkStopContext(parent context.Context, ctx *node.NodeContext) (context.Context, context.CancelFunc) {
	runCtx, cancel := context.WithCancel(parent)
	var engDone <-chan struct{}
	if ctx != nil && ctx.Context != nil {
		engDone = ctx.Context.Done()
	}
	var stopCh <-chan struct{}
	if ctx != nil {
		stopCh = ctx.Stop
	}

	go func() {
		select {
		case <-engDone:
			cancel()
		case <-stopCh:
			cancel()
		case <-runCtx.Done():
		}
	}()
	return runCtx, cancel
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
