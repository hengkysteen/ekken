package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"
)

const (
	actionCloudflareWorkersAI = "worker_ai"

	defaultCloudflareBaseURL = "https://api.cloudflare.com/client/v4"
	defaultCloudflareModel   = "@cf/black-forest-labs/flux-1-schnell"
	defaultTimeoutSec        = 120.0
)

var (
	cloudflareBaseURL = defaultCloudflareBaseURL
	httpClientFactory = func(timeout time.Duration) *http.Client {
		return &http.Client{Timeout: timeout}
	}
)

type ImageGenNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "image_gen",
				Tags:        []string{"AI"},
				Label:       "Image Gen",
				Icon:        "https://api.iconify.design/mdi/image-auto-adjust.svg",
				Description: "Generate images using AI image generation providers.",
			},
			DefaultAction: actionCloudflareWorkersAI,
			Actions: []node.Action{
				{
					Type:         actionCloudflareWorkersAI,
					Label:        "Workers AI",
					Description:  "Generate an image using Cloudflare Workers AI",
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
							Key:      "prompt",
							Type:     "string",
							Required: true,
							Label:    "Prompt",
						},
						{
							Key:      "negative_prompt",
							Type:     "string",
							Required: false,
							Label:    "Negative Prompt",
						},
						{
							Key:      "output_path",
							Type:     "string",
							Required: true,
							Label:    "Output Path",
						},
						{
							Key:      "options",
							Type:     "string",
							Required: false,
							Label:    "Options (JSON)",
							Default:  "{}",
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
									"helper":        "Click dropdown to fetch Text-to-Image models or type a custom model ID",
									"filterable":    true,
									"allow_create":  true,
									"clearable":     true,
									"depend_fields": []string{"account_id", "api_token"},
									"remote_select": map[string]any{
										"endpoint":      "/api/imagegen/models",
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
								Key:       "prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Describe the image to generate or use {{ variable }}...",
								},
							},
						},
						{
							{
								Key:       "negative_prompt",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Optional elements to avoid (supported by SDXL / Leonardo models)...",
								},
							},
						},
						{
							{
								Key:       "output_path",
								Component: "input",
								Flex:      24,
								Options: map[string]any{
									"placeholder":                        "/tmp/image.png or /tmp/images",
									"helper":                             "File or folder path to save the generated image",
									"native_file_picker_directory":       true,
									"native_file_picker_append_filename": "{ddmmyyyy}-image.png",
								},
							},
						},
						{
							{
								Key:       "options",
								Component: "jsonEditor",
								Flex:      24,
								Options: map[string]any{
									"height": "140px",
									"helper": `Optional model params & timeout, e.g. {"width": 1024, "height": 1024, "steps": 4, "guidance": 7.5, "seed": 42, "timeout": 120}`,
								},
							},
						},
						{
							{
								Key:       "preview_info",
								Component: "text",
								Flex:      24,
								Options: map[string]any{
									"text":  "To preview the generated image, open Workflow Logs (Render mode) or open the saved output_path.",
									"size":  "12px",
									"color": "var(--el-text-color-secondary)",
								},
							},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &ImageGenNode{Action: action}
		},
	})
}

func (n *ImageGenNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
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
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown action: %s", action)
	}
}

func (n *ImageGenNode) executeCloudflare(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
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

	prompt := n.resolveString(ctx, "prompt")
	if prompt == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("prompt is required")
	}

	outputPathRaw := n.resolveString(ctx, "output_path")
	if outputPathRaw == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	opts, timeoutSec, err := n.parseOptions(ctx)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	reqCtx, cancel := newStoppableContext(ctx, time.Duration(timeoutSec*float64(time.Second)))
	defer cancel()

	bodyReader, contentType, err := n.buildCloudflarePayload(ctx, model, prompt, opts)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to build request: %w", err)
	}

	endpoint := fmt.Sprintf(
		"%s/accounts/%s/ai/run/%s",
		strings.TrimRight(cloudflareBaseURL, "/"),
		url.PathEscape(accountID),
		escapeModelPath(model),
	)

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bodyReader)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", contentType)

	client := httpClientFactory(time.Duration(timeoutSec * float64(time.Second)))

	logger.Info(fmt.Sprintf("[ImageGen] %s model=%s", actionCloudflareWorkersAI, model))
	resp, err := client.Do(req)
	if err != nil {
		if isStopped(ctx) || errors.Is(err, context.Canceled) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("image generation request failed: %w", err)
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
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("Cloudflare API error (%d): %s", resp.StatusCode, extractAPIError(respBody, resp.Status))
	}

	imgBytes, mimeType, err := decodeCloudflareImage(respBody, resp.Header.Get("Content-Type"))
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	finalPath := resolveImageOutputPath(outputPathRaw, mimeType)
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to create output directory: %w", err)
	}
	if err := os.WriteFile(finalPath, imgBytes, 0o644); err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to write output image: %w", err)
	}

	result := map[string]any{
		"provider":    actionCloudflareWorkersAI,
		"model":       model,
		"mime_type":   mimeType,
		"size_bytes":  len(imgBytes),
		"output_path": finalPath,
	}

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: result,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}, nil
}

func (n *ImageGenNode) parseOptions(ctx *node.NodeContext) (map[string]any, float64, error) {
	timeoutSec := defaultTimeoutSec
	raw := n.resolveString(ctx, "options")
	if raw == "" {
		return map[string]any{}, timeoutSec, nil
	}

	var opts map[string]any
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		return nil, 0, fmt.Errorf("invalid options JSON: %w", err)
	}
	if opts == nil {
		return map[string]any{}, timeoutSec, nil
	}

	if rawTimeout, ok := opts["timeout"]; ok {
		if v, ok := toFloat(rawTimeout); ok && v > 0 {
			timeoutSec = v
		}
		delete(opts, "timeout")
	}

	return opts, timeoutSec, nil
}

func (n *ImageGenNode) buildCloudflarePayload(ctx *node.NodeContext, model, prompt string, opts map[string]any) (io.Reader, string, error) {
	payload := make(map[string]any, len(opts)+2)
	for k, v := range opts {
		if v == nil {
			continue
		}
		payload[k] = v
	}

	payload["prompt"] = prompt

	if neg := n.resolveString(ctx, "negative_prompt"); neg != "" {
		if _, exists := payload["negative_prompt"]; !exists {
			payload["negative_prompt"] = neg
		}
	}

	// Map generic "steps" to "num_steps" for Stable Diffusion / Dreamshaper models if not already set.
	if stepsFieldName(model) == "num_steps" {
		if stepsVal, hasSteps := payload["steps"]; hasSteps {
			if _, hasNumSteps := payload["num_steps"]; !hasNumSteps {
				payload["num_steps"] = stepsVal
			}
			delete(payload, "steps")
		}
	}

	if usesMultipart(model) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		keys := make([]string, 0, len(payload))
		for k := range payload {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			if err := w.WriteField(k, formatMultipartValue(payload[k])); err != nil {
				return nil, "", err
			}
		}
		if err := w.Close(); err != nil {
			return nil, "", err
		}
		return &buf, w.FormDataContentType(), nil
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}
	return bytes.NewReader(raw), "application/json", nil
}

func formatMultipartValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case bool:
		return strconv.FormatBool(val)
	default:
		b, err := json.Marshal(val)
		if err == nil {
			return string(b)
		}
		return fmt.Sprint(val)
	}
}

func toFloat(val any) (float64, bool) {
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

func usesMultipart(model string) bool {
	return strings.Contains(strings.ToLower(model), "flux-2")
}

func stepsFieldName(model string) string {
	lower := strings.ToLower(model)
	if strings.Contains(lower, "flux") || strings.Contains(lower, "leonardo") {
		return "steps"
	}
	return "num_steps"
}

func escapeModelPath(model string) string {
	parts := strings.Split(strings.Trim(strings.TrimSpace(model), "/"), "/")
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(part))
	}
	return strings.Join(escaped, "/")
}

func decodeCloudflareImage(body []byte, contentType string) ([]byte, string, error) {
	if len(body) == 0 {
		return nil, "", fmt.Errorf("empty response from Cloudflare Workers AI")
	}

	ct := strings.ToLower(strings.TrimSpace(contentType))
	trimmed := bytes.TrimSpace(body)
	looksJSON := strings.Contains(ct, "application/json") || (len(trimmed) > 0 && trimmed[0] == '{')

	if looksJSON {
		var envelope struct {
			Success *bool           `json:"success"`
			Result  json.RawMessage `json:"result"`
			Image   string          `json:"image"`
		}
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return nil, "", fmt.Errorf("failed to parse Cloudflare image response: %w", err)
		}
		if envelope.Success != nil && !*envelope.Success {
			return nil, "", fmt.Errorf("Cloudflare API error: %s", extractAPIError(trimmed, "request failed"))
		}

		b64 := strings.TrimSpace(envelope.Image)
		if b64 == "" && len(envelope.Result) > 0 {
			var resObj struct {
				Image string `json:"image"`
			}
			if err := json.Unmarshal(envelope.Result, &resObj); err == nil && strings.TrimSpace(resObj.Image) != "" {
				b64 = strings.TrimSpace(resObj.Image)
			} else {
				var resStr string
				if err := json.Unmarshal(envelope.Result, &resStr); err == nil {
					b64 = strings.TrimSpace(resStr)
				}
			}
		}

		if b64 == "" {
			return nil, "", fmt.Errorf("Cloudflare response did not contain image data")
		}

		if idx := strings.Index(b64, ","); idx != -1 && strings.HasPrefix(strings.ToLower(b64[:idx]), "data:") {
			b64 = strings.TrimSpace(b64[idx+1:])
		}

		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(b64)
			if err != nil {
				return nil, "", fmt.Errorf("failed to decode base64 image: %w", err)
			}
		}
		if len(decoded) == 0 {
			return nil, "", fmt.Errorf("decoded image data is empty")
		}
		return decoded, detectImageMIME(decoded, ""), nil
	}

	return body, detectImageMIME(body, ct), nil
}

func detectImageMIME(data []byte, headerCT string) string {
	detected := http.DetectContentType(data)
	if strings.HasPrefix(detected, "image/") {
		return detected
	}
	if semi := strings.Index(headerCT, ";"); semi != -1 {
		headerCT = strings.TrimSpace(headerCT[:semi])
	}
	if strings.HasPrefix(headerCT, "image/") {
		return headerCT
	}
	return "image/png"
}

func extensionForMIME(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}

func resolveImageOutputPath(raw, mimeType string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return p
	default:
		now := time.Now()
		return filepath.Join(p, fmt.Sprintf("%s-image-%d%s", now.Format("02012006"), now.UnixMilli(), extensionForMIME(mimeType)))
	}
}

func (n *ImageGenNode) resolveString(ctx *node.NodeContext, key string) string {
	raw, _ := node.FieldValue(n.Action, key).(string)
	if raw == "" {
		return ""
	}
	var vars map[string]any
	if ctx != nil {
		vars = ctx.Variables
	}
	return strings.TrimSpace(node.ParseTemplate(raw, vars))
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
