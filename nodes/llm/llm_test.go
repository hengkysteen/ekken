package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ekken/internal/api"
	"ekken/internal/db"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func withMockTransport(t *testing.T, fn roundTripFunc) {
	t.Helper()
	origFactory := httpClientFactory
	httpClientFactory = func(timeout time.Duration) *http.Client {
		return &http.Client{
			Timeout:   timeout,
			Transport: fn,
		}
	}
	t.Cleanup(func() {
		httpClientFactory = origFactory
	})
}

func jsonResponse(statusCode int, payload any) *http.Response {
	b, _ := json.Marshal(payload)
	return &http.Response{
		StatusCode: statusCode,
		Status:     http.StatusText(statusCode),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

func TestCloudflareWorkersAI_Success(t *testing.T) {
	var capturedURL string
	var capturedAuth string
	var capturedBody chatCompletionRequest

	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		capturedURL = req.URL.String()
		capturedAuth = req.Header.Get("Authorization")
		if err := json.NewDecoder(req.Body).Decode(&capturedBody); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		return jsonResponse(http.StatusOK, map[string]any{
			"model": "@cf/meta/llama-3.1-8b-instruct",
			"choices": []map[string]any{
				{
					"finish_reason": "stop",
					"message": map[string]any{
						"role":    "assistant",
						"content": "Hello from Cloudflare Workers AI",
					},
				},
			},
			"usage": map[string]any{
				"prompt_tokens":     10,
				"completion_tokens": 6,
				"total_tokens":      16,
			},
		}), nil
	})

	exec := &LLMNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "{{ cred.CF_ACCOUNT }}"},
				{Key: "api_token", Value: "{{ cred.CF_TOKEN }}"},
				{Key: "model", Value: "@cf/meta/llama-3.1-8b-instruct"},
				{Key: "system_prompt", Value: "You are concise."},
				{Key: "prompt", Value: "Say hi to {{ user }}"},
				{Key: "temperature", Value: 0.2},
				{Key: "max_tokens", Value: float64(256)},
			},
		},
	}

	ctx := &node.NodeContext{
		Context: context.Background(),
		Stop:    make(chan struct{}),
		Variables: map[string]any{
			"cred": map[string]any{
				"CF_ACCOUNT": "acc-123",
				"CF_TOKEN":   "cf-secret",
			},
			"user": "Ekken",
		},
	}

	res, err := exec.Execute(ctx)
	if err != nil {
		t.Fatalf("Execute returned unexpected error: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}
	wantURL := defaultCloudflareBaseURL + "/accounts/acc-123/ai/v1/chat/completions"
	if capturedURL != wantURL {
		t.Fatalf("URL = %q, want %q", capturedURL, wantURL)
	}
	if capturedAuth != "Bearer cf-secret" {
		t.Fatalf("Authorization = %q, want Bearer cf-secret", capturedAuth)
	}
	if len(capturedBody.Messages) != 2 || capturedBody.Messages[0].Role != "system" || capturedBody.Messages[1].Content != "Say hi to Ekken" {
		t.Fatalf("unexpected messages: %+v", capturedBody.Messages)
	}
	if capturedBody.Temperature == nil || *capturedBody.Temperature != 0.2 {
		t.Fatalf("unexpected temperature: %v", capturedBody.Temperature)
	}
	if capturedBody.MaxTokens == nil || *capturedBody.MaxTokens != 256 {
		t.Fatalf("unexpected max_tokens: %v", capturedBody.MaxTokens)
	}

	respMap, ok := res.Response.(map[string]any)
	if !ok {
		t.Fatalf("Response is not map[string]any: %T", res.Response)
	}
	choices, ok := respMap["choices"].([]any)
	if !ok || len(choices) != 1 {
		t.Fatalf("unexpected choices: %v", respMap["choices"])
	}
	msg := choices[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "Hello from Cloudflare Workers AI" {
		t.Fatalf("content = %v", msg["content"])
	}
}

func TestNvidiaNIM_Success(t *testing.T) {
	var capturedURL string
	var capturedAuth string

	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		capturedURL = req.URL.String()
		capturedAuth = req.Header.Get("Authorization")
		return jsonResponse(http.StatusOK, map[string]any{
			"model": "meta/llama-3.1-8b-instruct",
			"choices": []map[string]any{
				{
					"finish_reason": "stop",
					"message": map[string]any{
						"role":    "assistant",
						"content": "Hello from NVIDIA NIM",
					},
				},
			},
		}), nil
	})

	exec := &LLMNode{
		Action: node.Action{
			Type: actionNvidiaNIM,
			Fields: []node.NodeField{
				{Key: "api_key", Value: "{{ cred.NVIDIA_KEY }}"},
				{Key: "model", Value: "meta/llama-3.1-8b-instruct"},
				{Key: "prompt", Value: "Hello NIM"},
			},
		},
	}

	ctx := &node.NodeContext{
		Context: context.Background(),
		Stop:    make(chan struct{}),
		Variables: map[string]any{
			"cred": map[string]any{
				"NVIDIA_KEY": "nvapi-test-key",
			},
		},
	}

	res, err := exec.Execute(ctx)
	if err != nil {
		t.Fatalf("Execute returned unexpected error: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}
	wantURL := defaultNvidiaBaseURL + "/chat/completions"
	if capturedURL != wantURL {
		t.Fatalf("URL = %q, want %q", capturedURL, wantURL)
	}
	if capturedAuth != "Bearer nvapi-test-key" {
		t.Fatalf("Authorization = %q, want Bearer nvapi-test-key", capturedAuth)
	}

	respMap := res.Response.(map[string]any)
	choices := respMap["choices"].([]any)
	msg := choices[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "Hello from NVIDIA NIM" {
		t.Fatalf("content = %v", msg["content"])
	}
}

func TestLLMNode_APIError(t *testing.T) {
	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusUnauthorized, map[string]any{
			"errors": []map[string]any{
				{"message": "Invalid API token"},
			},
		}), nil
	})

	exec := &LLMNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "bad-token"},
				{Key: "prompt", Value: "Hi"},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context: context.Background(),
		Stop:    make(chan struct{}),
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}
}

func TestLLMNode_RespectsPreStopped(t *testing.T) {
	called := false
	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		called = true
		return jsonResponse(http.StatusOK, map[string]any{}), nil
	})

	stopCh := make(chan struct{})
	close(stopCh)

	exec := &LLMNode{
		Action: node.Action{
			Type: actionNvidiaNIM,
			Fields: []node.NodeField{
				{Key: "api_key", Value: "nvapi-key"},
				{Key: "prompt", Value: "Hi"},
			},
		},
	}

	_, err := exec.Execute(&node.NodeContext{
		Context: context.Background(),
		Stop:    stopCh,
	})
	if !errors.Is(err, node.ErrNodeStopped) {
		t.Fatalf("err = %v, want ErrNodeStopped", err)
	}
	if called {
		t.Fatal("HTTP transport should not be called when already stopped")
	}
}

func TestLLMNode_RespectsMidFlightStopChannel(t *testing.T) {
	started := make(chan struct{})
	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})

	stopCh := make(chan struct{})
	exec := &LLMNode{
		Action: node.Action{
			Type: actionNvidiaNIM,
			Fields: []node.NodeField{
				{Key: "api_key", Value: "nvapi-key"},
				{Key: "prompt", Value: "Take a long time"},
			},
		},
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := exec.Execute(&node.NodeContext{
			Context: context.Background(),
			Stop:    stopCh,
		})
		errCh <- err
	}()

	<-started
	close(stopCh)

	select {
	case err := <-errCh:
		if !errors.Is(err, node.ErrNodeStopped) {
			t.Fatalf("err = %v, want ErrNodeStopped", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Execute did not abort promptly when Stop channel was closed")
	}
}

func TestLLMNode_RespectsMidFlightContextCancel(t *testing.T) {
	started := make(chan struct{})
	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})

	parentCtx, cancel := context.WithCancel(context.Background())
	exec := &LLMNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "cf-token"},
				{Key: "prompt", Value: "Take a long time"},
			},
		},
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := exec.Execute(&node.NodeContext{
			Context: parentCtx,
			Stop:    make(chan struct{}),
		})
		errCh <- err
	}()

	<-started
	cancel()

	select {
	case err := <-errCh:
		if !errors.Is(err, node.ErrNodeStopped) {
			t.Fatalf("err = %v, want ErrNodeStopped", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Execute did not abort promptly when context was canceled")
	}
}

func TestListModels_CloudflareAndNvidia(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("cloudflare_workers_ai", func(t *testing.T) {
		var capturedURL string
		withMockTransport(t, func(req *http.Request) (*http.Response, error) {
			capturedURL = req.URL.String()
			return jsonResponse(http.StatusOK, map[string]any{
				"success": true,
				"result": []map[string]any{
					{"name": "@cf/qwen/qwen2.5-coder-32b-instruct"},
					{"name": "@cf/meta/llama-3.1-8b-instruct"},
				},
			}), nil
		})

		r := gin.New()
		(&Module{}).RegisterRoutes(r.Group("/api"))

		body, _ := json.Marshal(listModelsRequest{
			Provider:  actionCloudflareWorkersAI,
			AccountID: "acc-123",
			APIToken:  "cf-token",
		})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:11245/api/llm/models", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		api.LocalOnly(r, 11245, 5173).ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
		}
		if capturedURL != defaultCloudflareBaseURL+"/accounts/acc-123/ai/models/search?task=Text+Generation&per_page=100" {
			t.Fatalf("unexpected URL: %s", capturedURL)
		}

		var got []modelOption
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if len(got) != 2 || got[0].Value != "@cf/meta/llama-3.1-8b-instruct" {
			t.Fatalf("unexpected models: %+v", got)
		}
	})

	t.Run("nvidia_nim", func(t *testing.T) {
		var capturedURL string
		withMockTransport(t, func(req *http.Request) (*http.Response, error) {
			capturedURL = req.URL.String()
			return jsonResponse(http.StatusOK, map[string]any{
				"data": []map[string]any{
					{"id": "nvidia/llama-3.1-nemotron-70b-instruct"},
					{"id": "meta/llama-3.1-8b-instruct"},
				},
			}), nil
		})

		r := gin.New()
		(&Module{}).RegisterRoutes(r.Group("/api"))

		body, _ := json.Marshal(listModelsRequest{
			Provider: actionNvidiaNIM,
			APIKey:   "nvapi-test",
		})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:11245/api/llm/models", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		api.LocalOnly(r, 11245, 5173).ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
		}
		if capturedURL != defaultNvidiaBaseURL+"/models" {
			t.Fatalf("unexpected URL: %s", capturedURL)
		}

		var got []modelOption
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if len(got) != 2 || got[0].Value != "meta/llama-3.1-8b-instruct" {
			t.Fatalf("unexpected models: %+v", got)
		}
	})
}

func withTempHistoryDB(t *testing.T) {
	t.Helper()
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	setHistoryStore(database)
	t.Cleanup(func() {
		setHistoryStore(nil)
		_ = database.Close()
	})
}

func TestLLMNode_HistorySlidingWindowAndClear(t *testing.T) {
	withTempHistoryDB(t)

	var sentBatches [][]chatMessage
	turn := 0
	withMockTransport(t, func(req *http.Request) (*http.Response, error) {
		var body chatCompletionRequest
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		sentBatches = append(sentBatches, body.Messages)
		turn++
		return jsonResponse(http.StatusOK, map[string]any{
			"model": "meta/llama-3.1-8b-instruct",
			"choices": []map[string]any{
				{
					"finish_reason": "stop",
					"message": map[string]any{
						"role":    "assistant",
						"content": "reply-" + string(rune('0'+turn)),
					},
				},
			},
		}), nil
	})

	runTurn := func(sessionKey, prompt string) map[string]any {
		exec := &LLMNode{
			Action: node.Action{
				Type: actionNvidiaNIM,
				Fields: []node.NodeField{
					{Key: "api_key", Value: "nvapi-key"},
					{Key: "system_prompt", Value: "sys"},
					{Key: "prompt", Value: prompt},
					{Key: "history_enabled", Value: true},
					{Key: "history_window", Value: float64(2)},
				},
			},
		}
		res, err := exec.Execute(&node.NodeContext{
			Context:    context.Background(),
			Stop:       make(chan struct{}),
			WorkflowID: "wf-1",
			Metadata:   map[string]any{"plugin.event": map[string]any{"conversation_id": sessionKey}},
		})
		if err != nil {
			t.Fatalf("Execute(%q) failed: %v", prompt, err)
		}
		return res.Response.(map[string]any)
	}

	// Turn 1: [sys, user:q1] -> stored 1 turn
	_ = runTurn("sess-a", "q1")
	if len(sentBatches[0]) != 2 {
		t.Fatalf("turn 1 messages len = %d, want 2", len(sentBatches[0]))
	}

	// Turn 2: [sys, q1, reply-1, q2] -> stored 2 turns
	_ = runTurn("sess-a", "q2")
	if len(sentBatches[1]) != 4 {
		t.Fatalf("turn 2 messages len = %d, want 4", len(sentBatches[1]))
	}

	// Turn 3: window=2 -> sends [sys, q1, reply-1, q2, reply-2, q3], then prunes to last 2 turns (q2..reply-3)
	_ = runTurn("sess-a", "q3")
	if len(sentBatches[2]) != 6 {
		t.Fatalf("turn 3 messages len = %d, want 6", len(sentBatches[2]))
	}

	// Turn 4: should only include q2, reply-2, q3, reply-3 (q1 was pruned!)
	_ = runTurn("sess-a", "q4")
	if len(sentBatches[3]) != 6 || sentBatches[3][1].Content != "q2" {
		t.Fatalf("turn 4 sliding window mismatch: %+v", sentBatches[3])
	}

	// Session isolation: sess-b starts fresh
	_ = runTurn("sess-b", "hello-b")
	if len(sentBatches[4]) != 2 {
		t.Fatalf("sess-b should be isolated, got %+v", sentBatches[4])
	}

	// Clear History via store for sess-a
	deleted, err := getHistoryStore().Clear(context.Background(), "wf-1", "sess-a")
	if err != nil {
		t.Fatalf("Clear History failed: %v", err)
	}
	if deleted != 4 {
		t.Fatalf("deleted = %d, want 4", deleted)
	}

	// After clear, sess-a starts fresh while sess-b still intact
	_ = runTurn("sess-a", "q-fresh")
	if len(sentBatches[5]) != 2 {
		t.Fatalf("sess-a after clear should start fresh, got %+v", sentBatches[5])
	}
}
