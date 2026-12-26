package llm

import (
	"context"
	localapi "ekken/internal/api"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	apimodule "ekken/internal/api/module"
	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type Module struct{}

func init() {
	apimodule.RegisterModule(&Module{})
}

func (m *Module) Name() string {
	return "llm"
}

func (m *Module) Init(database *db.DB, _ config.Config) error {
	setHistoryStore(database)
	return nil
}

func (m *Module) RegisterRoutes(api *gin.RouterGroup) {
	h := &APIHandler{}
	g := api.Group("/llm")
	{
		g.POST("/models", localapi.RequireJSON, h.ListModels)
	}
}

type APIHandler struct{}

type listModelsRequest struct {
	Provider  string `json:"provider"`
	AccountID string `json:"account_id"`
	APIToken  string `json:"api_token"`
	APIKey    string `json:"api_key"`
}

type modelOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func (h *APIHandler) ListModels(c *gin.Context) {
	var req listModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	var (
		models []modelOption
		err    error
	)

	switch strings.TrimSpace(req.Provider) {
	case actionCloudflareWorkersAI:
		accountID := strings.TrimSpace(node.ParseTemplate(req.AccountID, nil))
		apiToken := strings.TrimSpace(node.ParseTemplate(req.APIToken, nil))
		if accountID == "" || apiToken == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "account_id and api_token are required"})
			return
		}
		models, err = fetchCloudflareModels(ctx, accountID, apiToken)
	case actionNvidiaNIM:
		apiKey := strings.TrimSpace(node.ParseTemplate(req.APIKey, nil))
		if apiKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "api_key is required"})
			return
		}
		models, err = fetchNvidiaModels(ctx, apiKey)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("unsupported provider: %s", req.Provider)})
		return
	}

	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, models)
}

func fetchCloudflareModels(ctx context.Context, accountID, apiToken string) ([]modelOption, error) {
	endpoint := fmt.Sprintf(
		"%s/accounts/%s/ai/models/search?task=%s&per_page=100",
		strings.TrimRight(cloudflareBaseURL, "/"),
		url.PathEscape(accountID),
		url.QueryEscape("Text Generation"),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Accept", "application/json")

	client := httpClientFactory(20 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch Cloudflare models: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read Cloudflare models response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Cloudflare API error (%d): %s", resp.StatusCode, extractAPIError(body, resp.Status))
	}

	var parsed struct {
		Result []struct {
			Name string `json:"name"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse Cloudflare models: %w", err)
	}

	seen := make(map[string]struct{}, len(parsed.Result))
	options := make([]modelOption, 0, len(parsed.Result))
	for _, item := range parsed.Result {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		options = append(options, modelOption{Label: name, Value: name})
	}
	sort.Slice(options, func(i, j int) bool {
		return options[i].Value < options[j].Value
	})
	return options, nil
}

func fetchNvidiaModels(ctx context.Context, apiKey string) ([]modelOption, error) {
	endpoint := fmt.Sprintf("%s/models", strings.TrimRight(nvidiaBaseURL, "/"))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")

	client := httpClientFactory(20 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch NVIDIA NIM models: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read NVIDIA NIM models response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("NVIDIA NIM API error (%d): %s", resp.StatusCode, extractAPIError(body, resp.Status))
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse NVIDIA NIM models: %w", err)
	}

	seen := make(map[string]struct{}, len(parsed.Data))
	options := make([]modelOption, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		options = append(options, modelOption{Label: id, Value: id})
	}
	sort.Slice(options, func(i, j int) bool {
		return options[i].Value < options[j].Value
	})
	return options, nil
}
