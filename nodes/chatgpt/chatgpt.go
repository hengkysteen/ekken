package chatgpt

import (
	"context"
	"fmt"
	"time"

	"ekken/internal/features/workflow/node"
	chromedpnode "ekken/nodes/chromedp"
)

const defaultTimeoutSec = 120.0

// ChatGPTNode executes prebuilt ChatGPT web automation actions using chromedp.
type ChatGPTNode struct {
	Action node.Action
}

func init() {
	chromeRequirement := []node.AutoLayout{
		{
			Key:       "chrome_requirement",
			Component: "text",
			Flex:      24,
			Options: map[string]any{
				"text":       "Requires Google Chrome; if using Runner, enable Wait for Completion.",
				"info_alert": true,
			},
		},
	}
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "chromedp_chatgpt",
				Tags:        []string{"Web Automation"},
				Label:       "ChatGPT",
				Icon:        "https://www.svgrepo.com/show/306500/openai.svg",
				Description: "Chromedp prebuilt node for ChatGPT web automation.",
				DependsOn: []node.DependsOn{
					{Node: "google_chrome", Action: "launch"},
				},
			},
			DefaultAction: "send_prompt",
			Actions: []node.Action{
				{
					Type:         "login",
					Label:        "Login",
					Description:  "Navigate to https://chatgpt.com/login and authenticate using the selected method",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{
							Key:      "method",
							Type:     "string",
							Required: true,
							Label:    "Login Method",
							Default:  "google",
							Options: []map[string]string{
								{"label": "Google", "value": "google"},
							},
						},
					},
					AutoLayout: [][]node.AutoLayout{
						chromeRequirement,
						{
							{
								Key:       "method",
								Component: "select",
								Flex:      24,
								Options: map[string]any{
									"helper": "Uses the Google account already signed in to the active Chrome profile",
								},
							},
						},
					},
				},
				{
					Type:         "send_prompt",
					Label:        "Send Prompt",
					Description:  "Send a prompt to ChatGPT web and capture the generated response",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "prompt", Type: "string", Required: true, Label: "Prompt", Default: ""},
						{Key: "new_chat", Type: "boolean", Required: false, Label: "New Chat", Default: false},
						{Key: "wait_for_response", Type: "boolean", Required: false, Label: "Wait for Response", Default: true},
						{Key: "conversation_url", Type: "string", Required: false, Label: "Conversation URL", Default: ""},
					},
					AutoLayout: [][]node.AutoLayout{
						chromeRequirement,
						{
							{
								Key:       "prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"rows":        4,
									"placeholder": "Write your prompt or use {{ ... }}",
								},
							},
						},
						{
							{
								Key:       "new_chat",
								Component: "switch",
								Flex:      12,
								Options: map[string]any{
									"helper": "Start a fresh conversation.",
								},
							},
							{
								Key:       "wait_for_response",
								Component: "switch",
								Flex:      12,
								Options: map[string]any{
									"helper": "Wait for the answer. Turn off to return after submitting.",
								},
							},
						},
						{
							{
								Key:       "conversation_url",
								Component: "input",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "https://chatgpt.com/c/... (optional)",
									"helper":      "Leave empty to continue in the active tab.",
									"visible_if":  map[string]any{"field": "new_chat", "values": []bool{false}},
								},
							},
						},
					},
				},
				{
					Type:         "logout",
					Label:        "Logout",
					Description:  "Sign out of ChatGPT in the active Chrome profile",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					AutoLayout:   [][]node.AutoLayout{chromeRequirement},
				},
			},
			GlobalFields: []node.NodeField{
				{Key: "timeout", Type: "number", Default: defaultTimeoutSec, Label: "Timeout (sec)"},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &ChatGPTNode{Action: action}
		},
	})
}

func (n *ChatGPTNode) getTimeout() time.Duration {
	timeoutSec := defaultTimeoutSec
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

// Execute runs the configured ChatGPT action on the active Chrome tab.
func (n *ChatGPTNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	if ctx != nil && ctx.Context != nil {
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

	actionCtx, actionCancel := context.WithTimeout(runCtx, n.getTimeout())
	defer actionCancel()

	action := n.Action.Type
	if action == "" {
		action = "send_prompt"
	}

	var res node.NodeExecutionResult
	switch action {
	case "login":
		res, err = n.login(actionCtx, ctx)
	case "send_prompt":
		res, err = n.sendPrompt(actionCtx, ctx)
	case "logout":
		res, err = n.logout(actionCtx)
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown chatgpt action: %s", action)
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

func jsonSuccessResult(payload map[string]any) node.NodeExecutionResult {
	return node.NodeExecutionResult{
		Handle:   "success",
		Response: payload,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}
}
