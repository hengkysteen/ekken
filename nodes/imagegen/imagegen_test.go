package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ekken/internal/api"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func withMockHTTPClient(t *testing.T, fn roundTripFunc) {
	t.Helper()
	prevFactory := httpClientFactory
	prevBaseURL := cloudflareBaseURL
	cloudflareBaseURL = "https://mock.cloudflare.local/client/v4"
	httpClientFactory = func(timeout time.Duration) *http.Client {
		return &http.Client{
			Timeout:   timeout,
			Transport: fn,
		}
	}
	t.Cleanup(func() {
		httpClientFactory = prevFactory
		cloudflareBaseURL = prevBaseURL
	})
}

// minimalValidPNG is a valid 1x1 transparent PNG byte sequence for MIME detection tests.
var minimalValidPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

// minimalJPEGHeader starts with valid JPEG magic bytes for MIME detection.
var minimalJPEGHeader = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}

func TestImageGenSpecRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("image_gen")
	if !ok {
		t.Fatal("expected image_gen node to be registered")
	}
	if spec.Meta.Label != "Image Gen" {
		t.Fatalf("Label = %q, want %q", spec.Meta.Label, "Image Gen")
	}
	if spec.DefaultAction != actionCloudflareWorkersAI {
		t.Fatalf("DefaultAction = %q, want %q", spec.DefaultAction, actionCloudflareWorkersAI)
	}
	if len(spec.Actions) != 1 || spec.Actions[0].Type != actionCloudflareWorkersAI {
		t.Fatalf("unexpected actions: %+v", spec.Actions)
	}

	act := spec.Actions[0]
	var foundOutputPathRequired bool
	for _, f := range act.Fields {
		if f.Key == "output_path" && f.Required {
			foundOutputPathRequired = true
		}
	}
	if !foundOutputPathRequired {
		t.Fatal("expected output_path field to be required")
	}

	var foundJSONEditor, foundPreviewInfo bool
	for _, row := range act.AutoLayout {
		for _, item := range row {
			if item.Key == "options" && item.Component == "jsonEditor" {
				foundJSONEditor = true
			}
			if item.Key == "preview_info" && item.Component == "text" {
				foundPreviewInfo = true
			}
		}
	}
	if !foundJSONEditor {
		t.Fatal("expected options jsonEditor in AutoLayout")
	}
	if !foundPreviewInfo {
		t.Fatal("expected preview_info text component in AutoLayout")
	}
}

func TestImageGen_CloudflareFlux1JSONBase64(t *testing.T) {
	var capturedURL string
	var capturedAuth string
	var capturedCT string
	var capturedPayload map[string]any
	var capturedTimeout time.Duration

	b64JPEG := base64.StdEncoding.EncodeToString(minimalJPEGHeader)

	prevFactory := httpClientFactory
	prevBaseURL := cloudflareBaseURL
	cloudflareBaseURL = "https://mock.cloudflare.local/client/v4"
	httpClientFactory = func(timeout time.Duration) *http.Client {
		capturedTimeout = timeout
		return &http.Client{
			Timeout: timeout,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				capturedURL = r.URL.String()
				capturedAuth = r.Header.Get("Authorization")
				capturedCT = r.Header.Get("Content-Type")
				body, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(body, &capturedPayload)

				respJSON := `{"success":true,"errors":[],"messages":[],"result":{"image":"` + b64JPEG + `"}}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(respJSON)),
				}, nil
			}),
		}
	}
	t.Cleanup(func() {
		httpClientFactory = prevFactory
		cloudflareBaseURL = prevBaseURL
	})

	outFile := filepath.Join(t.TempDir(), "sunset.jpg")
	exec := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "model", Value: "@cf/black-forest-labs/flux-1-schnell"},
				{Key: "prompt", Value: "a {{ subject }} at sunset"},
				{Key: "output_path", Value: outFile},
				{Key: "options", Value: `{"steps": 4, "seed": 42, "timeout": 45}`},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:   context.Background(),
		Stop:      make(chan struct{}),
		Variables: map[string]any{"subject": "cyberpunk cat"},
	})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}

	wantURL := "https://mock.cloudflare.local/client/v4/accounts/acc-123/ai/run/@cf/black-forest-labs/flux-1-schnell"
	if capturedURL != wantURL {
		t.Fatalf("URL = %q, want %q", capturedURL, wantURL)
	}
	if capturedAuth != "Bearer tok-xyz" {
		t.Fatalf("Authorization = %q, want Bearer tok-xyz", capturedAuth)
	}
	if capturedCT != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", capturedCT)
	}
	if capturedTimeout != 45*time.Second {
		t.Fatalf("timeout = %v, want 45s", capturedTimeout)
	}
	if capturedPayload["prompt"] != "a cyberpunk cat at sunset" {
		t.Fatalf("prompt = %v, want rendered template", capturedPayload["prompt"])
	}
	if capturedPayload["steps"] != float64(4) || capturedPayload["seed"] != float64(42) {
		t.Fatalf("unexpected payload: %+v", capturedPayload)
	}
	if _, exists := capturedPayload["timeout"]; exists {
		t.Fatalf("expected timeout to be stripped from model payload")
	}

	respMap, ok := res.Response.(map[string]any)
	if !ok {
		t.Fatalf("expected map response, got %T", res.Response)
	}
	if respMap["mime_type"] != "image/jpeg" {
		t.Fatalf("mime_type = %v, want image/jpeg", respMap["mime_type"])
	}
	if respMap["output_path"] != outFile {
		t.Fatalf("output_path = %v, want %q", respMap["output_path"], outFile)
	}
	if _, hasB64 := respMap["image_base64"]; hasB64 {
		t.Fatalf("expected no image_base64 in response")
	}
	saved, err := os.ReadFile(outFile)
	if err != nil || !bytes.Equal(saved, minimalJPEGHeader) {
		t.Fatalf("saved JPEG bytes mismatch (err=%v)", err)
	}
}

func TestImageGen_CloudflareSavesToFileAndDirectory(t *testing.T) {
	b64PNG := base64.StdEncoding.EncodeToString(minimalValidPNG)

	withMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		respJSON := `{"success":true,"result":{"image":"` + b64PNG + `"}}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(respJSON)),
		}, nil
	})

	tmpDir := t.TempDir()
	explicitPath := filepath.Join(tmpDir, "nested", "cat.png")

	exec := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "prompt", Value: "a cat"},
				{Key: "output_path", Value: explicitPath},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if err != nil {
		t.Fatalf("Execute (file) failed: %v", err)
	}
	respMap := res.Response.(map[string]any)
	if respMap["output_path"] != explicitPath {
		t.Fatalf("output_path = %v, want %q", respMap["output_path"], explicitPath)
	}
	if _, hasB64 := respMap["image_base64"]; hasB64 {
		t.Fatalf("expected image_base64 to be omitted when output_path is set")
	}

	saved, err := os.ReadFile(explicitPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if !bytes.Equal(saved, minimalValidPNG) {
		t.Fatalf("saved bytes mismatch")
	}

	dirOut := filepath.Join(tmpDir, "auto-dir")
	exec.Action.Fields[3].Value = dirOut
	res2, err := exec.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if err != nil {
		t.Fatalf("Execute (dir) failed: %v", err)
	}
	autoPath, _ := res2.Response.(map[string]any)["output_path"].(string)
	if !strings.HasPrefix(autoPath, dirOut) || !strings.HasSuffix(autoPath, ".png") {
		t.Fatalf("autoPath = %q, want under %q with .png suffix", autoPath, dirOut)
	}
	if _, err := os.Stat(autoPath); err != nil {
		t.Fatalf("expected auto-generated file to exist: %v", err)
	}
}

func TestImageGen_CloudflareFlux2UsesMultipart(t *testing.T) {
	var capturedCT string
	var capturedPrompt string
	var capturedSteps string
	var capturedWidth string

	b64PNG := base64.StdEncoding.EncodeToString(minimalValidPNG)

	withMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		capturedCT = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm failed: %v", err)
		}
		capturedPrompt = r.FormValue("prompt")
		capturedSteps = r.FormValue("steps")
		capturedWidth = r.FormValue("width")

		respJSON := `{"success":true,"result":{"image":"` + b64PNG + `"}}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(respJSON)),
		}, nil
	})

	outFile := filepath.Join(t.TempDir(), "mountain.png")
	exec := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "model", Value: "@cf/black-forest-labs/flux-2-dev"},
				{Key: "prompt", Value: "mountain sunrise"},
				{Key: "output_path", Value: outFile},
				{Key: "options", Value: `{"steps": 20, "width": 1024}`},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}
	if !strings.HasPrefix(capturedCT, "multipart/form-data;") {
		t.Fatalf("Content-Type = %q, want multipart/form-data", capturedCT)
	}
	if capturedPrompt != "mountain sunrise" || capturedSteps != "20" || capturedWidth != "1024" {
		t.Fatalf("unexpected multipart fields: prompt=%q steps=%q width=%q", capturedPrompt, capturedSteps, capturedWidth)
	}
}

func TestImageGen_CloudflareSDXLBinaryResponseAndNumSteps(t *testing.T) {
	var capturedPayload map[string]any

	withMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &capturedPayload)

		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader(minimalValidPNG)),
		}, nil
	})

	outFile := filepath.Join(t.TempDir(), "neon.png")
	exec := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "model", Value: "@cf/bytedance/stable-diffusion-xl-lightning"},
				{Key: "prompt", Value: "neon street"},
				{Key: "negative_prompt", Value: "blurry"},
				{Key: "output_path", Value: outFile},
				{Key: "options", Value: `{"steps": 8, "width": 768, "height": 768, "guidance": 7.5, "seed": 42}`},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if capturedPayload["num_steps"] != float64(8) {
		t.Fatalf("num_steps = %v, want 8", capturedPayload["num_steps"])
	}
	if _, hasSteps := capturedPayload["steps"]; hasSteps {
		t.Fatalf("expected SDXL to send num_steps, not steps")
	}
	if capturedPayload["negative_prompt"] != "blurry" || capturedPayload["guidance"] != 7.5 || capturedPayload["seed"] != float64(42) {
		t.Fatalf("unexpected SDXL payload: %+v", capturedPayload)
	}

	respMap := res.Response.(map[string]any)
	if respMap["mime_type"] != "image/png" {
		t.Fatalf("mime_type = %v, want image/png", respMap["mime_type"])
	}
	if respMap["size_bytes"] != len(minimalValidPNG) {
		t.Fatalf("size_bytes = %v, want %d", respMap["size_bytes"], len(minimalValidPNG))
	}
	if respMap["output_path"] != outFile {
		t.Fatalf("output_path = %v, want %q", respMap["output_path"], outFile)
	}
	saved, err := os.ReadFile(outFile)
	if err != nil || !bytes.Equal(saved, minimalValidPNG) {
		t.Fatalf("saved PNG bytes mismatch (err=%v)", err)
	}
}

func TestImageGen_ErrorsAndStop(t *testing.T) {
	// Respects pre-stopped channel
	stopCh := make(chan struct{})
	close(stopCh)
	exec := &ImageGenNode{Action: node.Action{Type: actionCloudflareWorkersAI}}
	if _, err := exec.Execute(&node.NodeContext{Context: context.Background(), Stop: stopCh}); !errors.Is(err, node.ErrNodeStopped) {
		t.Fatalf("err = %v, want ErrNodeStopped", err)
	}

	// Missing output_path fails fast before HTTP call
	httpCalled := false
	withMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		httpCalled = true
		return nil, errors.New("unexpected HTTP call")
	})
	execMissingOut := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "prompt", Value: "hello"},
			},
		},
	}
	resMiss, errMiss := execMissingOut.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if errMiss == nil || !strings.Contains(errMiss.Error(), "output_path is required") {
		t.Fatalf("expected output_path is required error, got res=%+v err=%v", resMiss, errMiss)
	}
	if resMiss.Handle != "error" || httpCalled {
		t.Fatalf("expected error handle without HTTP call, handle=%q httpCalled=%v", resMiss.Handle, httpCalled)
	}

	// Invalid options JSON returns error handle
	execBadJSON := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "prompt", Value: "hello"},
				{Key: "output_path", Value: filepath.Join(t.TempDir(), "out.png")},
				{Key: "options", Value: `{bad json`},
			},
		},
	}
	resBad, errBad := execBadJSON.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if errBad == nil || !strings.Contains(errBad.Error(), "invalid options JSON") {
		t.Fatalf("expected invalid options JSON error, got res=%+v err=%v", resBad, errBad)
	}
	if resBad.Handle != "error" {
		t.Fatalf("Handle = %q, want error", resBad.Handle)
	}

	// Cloudflare HTTP 400 error extraction
	withMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadRequest,
			Status:     "400 Bad Request",
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"success":false,"errors":[{"code":5006,"message":"steps must be <= 8"}]}`)),
		}, nil
	})

	execWithFields := &ImageGenNode{
		Action: node.Action{
			Type: actionCloudflareWorkersAI,
			Fields: []node.NodeField{
				{Key: "account_id", Value: "acc-123"},
				{Key: "api_token", Value: "tok-xyz"},
				{Key: "prompt", Value: "hello"},
				{Key: "output_path", Value: filepath.Join(t.TempDir(), "err.png")},
			},
		},
	}

	res, err := execWithFields.Execute(&node.NodeContext{Context: context.Background(), Stop: make(chan struct{})})
	if err == nil || !strings.Contains(err.Error(), "steps must be <= 8") {
		t.Fatalf("expected extracted Cloudflare error, got res=%+v err=%v", res, err)
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}
}

func TestImageGen_ListModelsAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var capturedURL string
	withMockHTTPClient(t, func(r *http.Request) (*http.Response, error) {
		capturedURL = r.URL.String()
		body := `{"success":true,"result":[
			{"name":"@cf/leonardo/lucid-origin"},
			{"name":"@cf/black-forest-labs/flux-1-schnell"},
			{"name":"@cf/black-forest-labs/flux-1-schnell"}
		]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})

	router := gin.New()
	(&Module{}).RegisterRoutes(router.Group("/api"))

	reqBody := `{"provider":"worker_ai","account_id":"acc-123","api_token":"tok-xyz"}`
	req := httptest.NewRequest(http.MethodPost, "http://localhost:11245/api/imagegen/models", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost:11245")
	rec := httptest.NewRecorder()
	api.LocalOnly(router, 11245, 0).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(capturedURL, "task=Text-to-Image") {
		t.Fatalf("URL = %q, want task=Text-to-Image", capturedURL)
	}

	var opts []modelOption
	if err := json.Unmarshal(rec.Body.Bytes(), &opts); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("len(opts) = %d, want 2 deduplicated models", len(opts))
	}
	if opts[0].Value != "@cf/black-forest-labs/flux-1-schnell" || opts[1].Value != "@cf/leonardo/lucid-origin" {
		t.Fatalf("unexpected sorted models: %+v", opts)
	}
}
