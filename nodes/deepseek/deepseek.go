package deepseek

import (
	"context"
	"fmt"
	"time"

	"ekken/internal/features/workflow/node"
	chromedpnode "ekken/nodes/chromedp"
)

const defaultTimeout = 120 * time.Second

func init() {
	responseType := &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"}
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "chromedp_deepseek",
				Tags:        []string{"Web Automation"},
				Label:       "DeepSeek",
				Icon:        "https://i.imageupload.app/79a53627d710841e7e1e.svg",
				Description: "Use DeepSeek Web in the active Chrome profile.",
				DependsOn:   []node.DependsOn{{Node: "google_chrome", Action: "launch"}},
			},
			DefaultAction: "send_prompt",
			Actions: []node.Action{
				{
					Type:         "login",
					Label:        "Login",
					Description:  "Open DeepSeek Web and wait for the active Chrome profile to sign in.",
					HasResponse:  true,
					ResponseType: responseType,
					Fields: []node.NodeField{
						{Key: "method", Type: "string", Label: "Login Method", Default: "google",
							Options: []map[string]string{{"label": "Google", "value": "google"}, {"label": "Manual", "value": "manual"}}},
						{Key: "google_email", Type: "string", Label: "Google Account Email"},
						{Key: "email", Type: "string", Label: "Phone Number or Email Address"},
						{Key: "password", Type: "string", Label: "Password"},
					},
					AutoLayout: [][]node.AutoLayout{
						{{Key: "method", Component: "select", Flex: 24,
							Options: map[string]any{"helper": "Complete any additional verification in Chrome."}}},
						{{Key: "google_email", Component: "input", Flex: 24, Options: map[string]any{
							"helper":     "Select this account when Google asks. Leave blank to choose in Chrome.",
							"visible_if": map[string]any{"field": "method", "values": []string{"google"}},
						}}},
						{{Key: "email", Component: "input", Flex: 24, Options: map[string]any{
							"placeholder": "Phone number / email address",
							"visible_if":  map[string]any{"field": "method", "values": []string{"manual"}},
						}}},
						{{Key: "password", Component: "input", Flex: 24, Options: map[string]any{
							"show_password": true, "credential_picker": true,
							"visible_if": map[string]any{"field": "method", "values": []string{"manual"}},
						}}},
					},
				},
				{
					Type: "send_prompt", Label: "Send Prompt", Description: "Send a prompt and capture the reply from DeepSeek Web.",
					HasResponse: true, ResponseType: responseType,
					Fields: []node.NodeField{
						{Key: "prompt", Type: "string", Label: "Prompt", Required: true},
						{Key: "new_chat", Type: "boolean", Label: "New Chat", Default: false},
						{Key: "wait_for_response", Type: "boolean", Label: "Wait for Response", Default: true},
						{Key: "conversation_url", Type: "string", Label: "Conversation URL"},
					},
					AutoLayout: [][]node.AutoLayout{
						{{Key: "prompt", Component: "textarea", Flex: 24, Options: map[string]any{
							"rows": 4, "placeholder": "Write your prompt or use {{ ... }}",
						}}},
						{
							{Key: "new_chat", Component: "switch", Flex: 12},
							{Key: "wait_for_response", Component: "switch", Flex: 12},
						},
						{{Key: "conversation_url", Component: "input", Flex: 24, Options: map[string]any{
							"placeholder": "https://chat.deepseek.com/a/chat/s/... (optional)",
							"visible_if":  map[string]any{"field": "new_chat", "values": []bool{false}},
						}}},
					},
				},
			},
			GlobalFields:  []node.NodeField{{Key: "timeout", Type: "number", Label: "Timeout (sec)", Default: defaultTimeout.Seconds()}},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor { return &DeepSeekNode{Action: action} },
	})
}

type DeepSeekNode struct {
	Action node.Action
}

func (n *DeepSeekNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	action := n.Action.Type
	if action == "" {
		action = "send_prompt"
	}
	method, _ := node.FieldValue(n.Action, "method").(string)
	if method == "" {
		method = "google"
	}
	if action != "login" && action != "send_prompt" {
		return node.NodeExecutionResult{}, fmt.Errorf("unknown DeepSeek action %q", action)
	}
	if action == "login" && method != "google" && method != "manual" {
		return node.NodeExecutionResult{}, fmt.Errorf("unsupported DeepSeek login method %q", method)
	}
	if ctx == nil {
		return node.NodeExecutionResult{}, fmt.Errorf("DeepSeek requires a workflow context")
	}
	if err := workflowStopped(ctx); err != nil {
		return node.NodeExecutionResult{}, err
	}
	tab, err := chromedpnode.GetOrCreateTab(ctx)
	if err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("open DeepSeek browser tab: %w", err)
	}

	timeout := defaultTimeout
	var seconds float64
	switch value := node.FieldValue(n.Action, "timeout").(type) {
	case float64:
		seconds = value
	case int:
		seconds = float64(value)
	}
	if seconds > 0 && seconds < float64(1<<63)/float64(time.Second) {
		if duration := time.Duration(seconds * float64(time.Second)); duration > 0 {
			timeout = duration
		}
	}
	actionCtx, cancel := context.WithTimeout(tab, timeout)
	defer cancel()
	if ctx.Context != nil {
		defer context.AfterFunc(ctx.Context, cancel)()
	}
	go func() {
		select {
		case <-ctx.Stop:
			cancel()
		case <-actionCtx.Done():
		}
	}()

	var payload map[string]any
	if action == "send_prompt" {
		payload, err = n.sendPrompt(actionCtx, ctx)
	} else {
		payload, err = n.runLogin(actionCtx, ctx.Variables, method)
	}
	if stopErr := workflowStopped(ctx); stopErr != nil {
		return node.NodeExecutionResult{}, stopErr
	}
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	return node.NodeExecutionResult{
		Handle:   "success",
		Response: payload,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}, nil
}

func workflowStopped(ctx *node.NodeContext) error {
	select {
	case <-ctx.Stop:
		return node.ErrNodeStopped
	default:
		if ctx.Context != nil {
			return ctx.Context.Err()
		}
		return nil
	}
}
