package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"
)

const (
	actionCloudflareWorkersAI = "worker_ai"
	actionNvidiaNIM           = "nvidia_nim"

	defaultCloudflareBaseURL = "https://api.cloudflare.com/client/v4"
	defaultNvidiaBaseURL     = "https://integrate.api.nvidia.com/v1"

	defaultCloudflareModel = "@cf/meta/llama-3.1-8b-instruct"
	defaultNvidiaModel     = "meta/llama-3.1-8b-instruct"
	defaultTimeoutSec      = 60.0
	defaultTemperature     = 0.7
	defaultMaxTokens       = 4096
)

var (
	cloudflareBaseURL = defaultCloudflareBaseURL
	nvidiaBaseURL     = defaultNvidiaBaseURL
	httpClientFactory = func(timeout time.Duration) *http.Client {
		return &http.Client{Timeout: timeout}
	}
)

type LLMNode struct {
	Action node.Action
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	MaxTokens   *int          `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage map[string]any `json:"usage,omitempty"`
	// Fallback fields for non-OpenAI Cloudflare responses
	Result struct {
		Response string `json:"response"`
	} `json:"result"`
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "llm",
				Tags:        []string{"AI"},
				Label:       "LLM",
				Icon:        "https://api.iconify.design/mdi/creation.svg",
				Description: "Generate text completions using LLM providers.",
			},
			DefaultAction: actionCloudflareWorkersAI,
			Actions: []node.Action{
				{
					Type:         actionCloudflareWorkersAI,
					Label:        "Workers AI",
					Description:  "Run chat completion using Cloudflare Workers AI",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{
							Key:      "account_id",
							Type:     "string",
							Required: true,
							Label:    "Account ID",
						},
						{
							Key:      "api_token",
							Type:     "string",
							Required: true,
							Label:    "API Token",
						},
						{
							Key:      "model",
							Type:     "string",
							Required: true,
							Label:    "Model",
							Default:  defaultCloudflareModel,
						},
						{
							Key:      "system_prompt",
							Type:     "string",
							Required: false,
							Label:    "System Prompt",
						},
						{
							Key:      "prompt",
							Type:     "string",
							Required: true,
							Label:    "Prompt",
						},
						{
							Key:      "history_enabled",
							Type:     "boolean",
							Required: false,
							Label:    "History Mode",
							Default:  false,
						},
						{
							Key:      "session_key",
							Type:     "string",
							Required: false,
							Label:    "Session Key",
						},
						{
							Key:      "history_window",
							Type:     "number",
							Required: false,
							Label:    "History Window",
							Default:  defaultHistoryWindow,
						},
						{
							Key:     "temperature",
							Type:    "number",
							Label:   "Temperature",
							Default: defaultTemperature,
						},
						{
							Key:     "max_tokens",
							Type:    "number",
							Label:   "Max Tokens",
							Default: defaultMaxTokens,
						},
						{
							Key:     "timeout",
							Type:    "number",
							Label:   "Timeout (sec)",
							Default: defaultTimeoutSec,
						},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{
								Key:       "account_id",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"credential_picker": true,
									"placeholder":       "Cloudflare Account ID",
									"helper":            "Supports {{ cred.* }} variables",
								},
							},
							{
								Key:       "api_token",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"credential_picker": true,
									"placeholder":       "Cloudflare API Token",
									"helper":            "Token with Workers AI Read/Run permission",
								},
							},
						},
						{
							{
								Key:       "model",
								Component: "select",
								Flex:      24,
								Options: map[string]any{
									"placeholder":   defaultCloudflareModel,
									"helper":        "Click dropdown to fetch models or type a custom model ID",
									"filterable":    true,
									"allow_create":  true,
									"clearable":     true,
									"depend_fields": []string{"account_id", "api_token"},
									"remote_select": map[string]any{
										"endpoint":      "/api/llm/models",
										"method":        "POST",
										"fetch_on_open": true,
										"params": map[string]any{
											"provider": actionCloudflareWorkersAI,
										},
									},
								},
							},
						},
						{
							{
								Key:       "system_prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Optional system instructions...",
								},
							},
						},
						{
							{
								Key:       "prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Enter your prompt or {{ variable }}...",
								},
							},
						},
						{
							{
								Key:       "history_enabled",
								Component: "switch",
								Flex:      24,
								Options: map[string]any{
									"helper": "Remember recent conversation turns across runs",
								},
							},
						},
						{
							{
								Key:       "session_key",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder":      "Auto-generated or {{ variable }}",
									"helper":           "Unique session ID (supports {{ variable }})",
									"auto_generate_id": map[string]any{"prefix": "sess_", "bytes": 6},
									"visible_if": map[string]any{
										"field":  "history_enabled",
										"values": []any{true},
									},
								},
							},
							{
								Key:       "history_window",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"helper": "Last N turns to keep",
									"min":    1,
									"max":    100,
									"visible_if": map[string]any{
										"field":  "history_enabled",
										"values": []any{true},
									},
								},
							},
						},
						{
							{
								Key:       "temperature",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min":  0,
									"max":  2,
									"step": 0.1,
								},
							},
							{
								Key:       "max_tokens",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min": 1,
								},
							},
							{
								Key:       "timeout",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min": 1,
								},
							},
						},
					},
				},
				{
					Type:         actionNvidiaNIM,
					Label:        "NVIDIA NIM",
					Description:  "Run chat completion using NVIDIA NIM",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{
							Key:      "api_key",
							Type:     "string",
							Required: true,
							Label:    "API Key",
						},
						{
							Key:      "model",
							Type:     "string",
							Required: true,
							Label:    "Model",
							Default:  defaultNvidiaModel,
						},
						{
							Key:      "system_prompt",
							Type:     "string",
							Required: false,
							Label:    "System Prompt",
						},
						{
							Key:      "prompt",
							Type:     "string",
							Required: true,
							Label:    "Prompt",
						},
						{
							Key:      "history_enabled",
							Type:     "boolean",
							Required: false,
							Label:    "History Mode",
							Default:  false,
						},
						{
							Key:      "session_key",
							Type:     "string",
							Required: false,
							Label:    "Session Key",
						},
						{
							Key:      "history_window",
							Type:     "number",
							Required: false,
							Label:    "History Window",
							Default:  defaultHistoryWindow,
						},
						{
							Key:     "temperature",
							Type:    "number",
							Label:   "Temperature",
							Default: defaultTemperature,
						},
						{
							Key:     "max_tokens",
							Type:    "number",
							Label:   "Max Tokens",
							Default: defaultMaxTokens,
						},
						{
							Key:     "timeout",
							Type:    "number",
							Label:   "Timeout (sec)",
							Default: defaultTimeoutSec,
						},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{
								Key:       "api_key",
								Component: "input",
								Flex:      24,
								Options: map[string]any{
									"credential_picker": true,
									"placeholder":       "nvapi-...",
									"helper":            "NVIDIA NIM API Key (supports {{ cred.* }})",
								},
							},
						},
						{
							{
								Key:       "model",
								Component: "select",
								Flex:      24,
								Options: map[string]any{
									"placeholder":   defaultNvidiaModel,
									"helper":        "Click dropdown to fetch models or type a custom model ID",
									"filterable":    true,
									"allow_create":  true,
									"clearable":     true,
									"depend_fields": []string{"api_key"},
									"remote_select": map[string]any{
										"endpoint":      "/api/llm/models",
										"method":        "POST",
										"fetch_on_open": true,
										"params": map[string]any{
											"provider": actionNvidiaNIM,
										},
									},
								},
							},
						},
						{
							{
								Key:       "system_prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Optional system instructions...",
								},
							},
						},
						{
							{
								Key:       "prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Enter your prompt or {{ variable }}...",
								},
							},
						},
						{
							{
								Key:       "history_enabled",
								Component: "switch",
								Flex:      24,
								Options: map[string]any{
									"helper": "Remember recent conversation turns across runs",
								},
							},
						},
						{
							{
								Key:       "session_key",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder":      "Auto-generated or {{ variable }}",
									"helper":           "Unique session ID (supports {{ variable }})",
									"auto_generate_id": map[string]any{"prefix": "sess_", "bytes": 6},
									"visible_if": map[string]any{
										"field":  "history_enabled",
										"values": []any{true},
									},
								},
							},
							{
								Key:       "history_window",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"helper": "Last N turns to keep",
									"min":    1,
									"max":    100,
									"visible_if": map[string]any{
										"field":  "history_enabled",
										"values": []any{true},
									},
								},
							},
						},
						{
							{
								Key:       "temperature",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min":  0,
									"max":  2,
									"step": 0.1,
								},
							},
							{
								Key:       "max_tokens",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min": 1,
								},
							},
							{
								Key:       "timeout",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min": 1,
								},
							},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &LLMNode{Action: action}
		},
	})
}

func (n *LLMNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	action := n.Action.Type
	if action == "" {
		action = actionCloudflareWorkersAI
	}

	switch action {
	case actionCloudflareWorkersAI:
		return n.executeCloudflare(ctx)
	case actionNvidiaNIM:
		return n.executeNvidiaNIM(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown action: %s", action)
	}
}

func (n *LLMNode) executeCloudflare(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	accountID := n.resolveString(ctx, "account_id")
	if accountID == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("account_id is required")
	}

	apiToken := n.resolveString(ctx, "api_token")
	if apiToken == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("api_token is required")
	}

	model := n.resolveString(ctx, "model")
	if model == "" {
		model = defaultCloudflareModel
	}

	endpoint := fmt.Sprintf("%s/accounts/%s/ai/v1/chat/completions", strings.TrimRight(cloudflareBaseURL, "/"), url.PathEscape(accountID))
	return n.executeChatCompletion(ctx, actionCloudflareWorkersAI, endpoint, apiToken, model)
}

func (n *LLMNode) executeNvidiaNIM(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	apiKey := n.resolveString(ctx, "api_key")
	if apiKey == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("api_key is required")
	}

	model := n.resolveString(ctx, "model")
	if model == "" {
		model = defaultNvidiaModel
	}

	endpoint := fmt.Sprintf("%s/chat/completions", strings.TrimRight(nvidiaBaseURL, "/"))
	return n.executeChatCompletion(ctx, actionNvidiaNIM, endpoint, apiKey, model)
}

func (n *LLMNode) executeChatCompletion(ctx *node.NodeContext, provider, endpoint, bearerToken, model string) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	prompt := n.resolveString(ctx, "prompt")
	if prompt == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("prompt is required")
	}

	timeoutSec := defaultTimeoutSec
	if v, ok := n.resolveFloat("timeout"); ok && v > 0 {
		timeoutSec = v
	}

	reqCtx, cancel := newStoppableContext(ctx, time.Duration(timeoutSec*float64(time.Second)))
	defer cancel()

	historyEnabled := n.resolveBool("history_enabled")
	workflowID := resolveWorkflowID(ctx)
	sessionKey := n.resolveString(ctx, "session_key")
	if sessionKey == "" {
		sessionKey = "*"
	}
	historyWindow := defaultHistoryWindow
	if w, ok := n.resolveInt("history_window"); ok && w > 0 {
		historyWindow = w
	}

	var historyMsgs []chatMessage
	if historyEnabled {
		store := getHistoryStore()
		if store == nil {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("LLM history store is not initialized")
		}
		var err error
		historyMsgs, err = store.LoadWindow(reqCtx, workflowID, sessionKey, historyWindow)
		if err != nil {
			if isStopped(ctx) || errors.Is(err, context.Canceled) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			return node.NodeExecutionResult{Handle: "error"}, err
		}
	}

	systemPrompt := n.resolveString(ctx, "system_prompt")
	messages := make([]chatMessage, 0, len(historyMsgs)+2)
	if systemPrompt != "" {
		messages = append(messages, chatMessage{Role: "system", Content: systemPrompt})
	}
	messages = append(messages, historyMsgs...)
	messages = append(messages, chatMessage{Role: "user", Content: prompt})

	payload := chatCompletionRequest{
		Model:    model,
		Messages: messages,
	}

	if temp, ok := n.resolveFloat("temperature"); ok {
		payload.Temperature = &temp
	}
	if maxTokens, ok := n.resolveInt("max_tokens"); ok && maxTokens > 0 {
		payload.MaxTokens = &maxTokens
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := httpClientFactory(time.Duration(timeoutSec * float64(time.Second)))

	logger.Info(fmt.Sprintf("[LLM] %s model=%s", provider, model))
	resp, err := client.Do(req)
	if err != nil {
		if isStopped(ctx) || errors.Is(err, context.Canceled) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("LLM request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		if isStopped(ctx) || errors.Is(err, context.Canceled) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to read response: %w", err)
	}

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	if resp.StatusCode >= 400 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("LLM API error (%d): %s", resp.StatusCode, extractAPIError(respBody, resp.Status))
	}

	var rawResponse any
	if err := json.Unmarshal(respBody, &rawResponse); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to parse LLM response: %w", err)
	}

	if historyEnabled {
		var parsed chatCompletionResponse
		_ = json.Unmarshal(respBody, &parsed)
		content, _ := extractCompletionContent(parsed)
		if _, err := getHistoryStore().AppendTurn(reqCtx, workflowID, sessionKey, prompt, content, historyWindow); err != nil {
			if isStopped(ctx) || errors.Is(err, context.Canceled) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			return node.NodeExecutionResult{Handle: "error"}, err
		}
	}

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: rawResponse,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}, nil
}

func (n *LLMNode) resolveString(ctx *node.NodeContext, key string) string {
	raw, _ := node.FieldValue(n.Action, key).(string)
	if raw == "" {
		return ""
	}
	return strings.TrimSpace(node.ParseTemplate(raw, ctx.Variables))
}

func (n *LLMNode) resolveFloat(key string) (float64, bool) {
	val := node.FieldValue(n.Action, key)
	switch v := val.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func (n *LLMNode) resolveInt(key string) (int, bool) {
	f, ok := n.resolveFloat(key)
	if !ok {
		return 0, false
	}
	return int(f), true
}

func (n *LLMNode) resolveBool(key string) bool {
	val := node.FieldValue(n.Action, key)
	switch v := val.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default:
		return false
	}
}

func (n *LLMNode) resolveSessionKey(ctx *node.NodeContext) string {
	key := n.resolveString(ctx, "session_key")
	if key == "" {
		return resolveWorkflowID(ctx)
	}
	return key
}

func resolveWorkflowID(ctx *node.NodeContext) string {
	if ctx != nil && strings.TrimSpace(ctx.WorkflowID) != "" {
		return strings.TrimSpace(ctx.WorkflowID)
	}
	return "default"
}

func isStopped(ctx *node.NodeContext) bool {
	if ctx == nil {
		return false
	}
	if ctx.Stop != nil {
		select {
		case <-ctx.Stop:
			return true
		default:
		}
	}
	if ctx.Context != nil && ctx.Context.Err() != nil {
		return true
	}
	return false
}

func newStoppableContext(ctx *node.NodeContext, timeout time.Duration) (context.Context, context.CancelFunc) {
	parent := context.Background()
	if ctx != nil && ctx.Context != nil {
		parent = ctx.Context
	}

	reqCtx, cancel := context.WithTimeout(parent, timeout)
	if ctx == nil || ctx.Stop == nil {
		return reqCtx, cancel
	}

	stopDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Stop:
			cancel()
		case <-reqCtx.Done():
		case <-stopDone:
		}
	}()

	return reqCtx, func() {
		close(stopDone)
		cancel()
	}
}

func extractCompletionContent(parsed chatCompletionResponse) (string, string) {
	if len(parsed.Choices) > 0 {
		choice := parsed.Choices[0]
		switch c := choice.Message.Content.(type) {
		case string:
			return c, choice.FinishReason
		case []any:
			var parts []string
			for _, item := range c {
				if m, ok := item.(map[string]any); ok {
					if text, ok := m["text"].(string); ok {
						parts = append(parts, text)
					}
				}
			}
			return strings.Join(parts, ""), choice.FinishReason
		}
		return "", choice.FinishReason
	}
	return parsed.Result.Response, ""
}

func extractAPIError(body []byte, fallback string) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return fallback
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err == nil {
		if errObj, ok := payload["error"].(map[string]any); ok {
			if msg, ok := errObj["message"].(string); ok && strings.TrimSpace(msg) != "" {
				return msg
			}
		}
		if errStr, ok := payload["error"].(string); ok && strings.TrimSpace(errStr) != "" {
			return errStr
		}
		if detail, ok := payload["detail"].(string); ok && strings.TrimSpace(detail) != "" {
			return detail
		}
		if errs, ok := payload["errors"].([]any); ok && len(errs) > 0 {
			if first, ok := errs[0].(map[string]any); ok {
				if msg, ok := first["message"].(string); ok && strings.TrimSpace(msg) != "" {
					return msg
				}
			}
		}
	}

	if len(trimmed) > 300 {
		return trimmed[:300] + "..."
	}
	return trimmed
}
