package imagegen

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
	return "imagegen"
}

func (m *Module) Init(_ *db.DB, _ config.Config) error {
	return nil
}

func (m *Module) RegisterRoutes(api *gin.RouterGroup) {
	h := &APIHandler{}
	g := api.Group("/imagegen")
	{
		g.POST("/models", localapi.RequireJSON, h.ListModels)
	}
}

type APIHandler struct{}

type listModelsRequest struct {
	Provider  string `json:"provider"`
	AccountID string `json:"account_id"`
	APIToken  string `json:"api_token"`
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
		models, err = fetchCloudflareImageModels(ctx, accountID, apiToken)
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

func fetchCloudflareImageModels(ctx context.Context, accountID, apiToken string) ([]modelOption, error) {
	endpoint := fmt.Sprintf(
		"%s/accounts/%s/ai/models/search?task=%s&per_page=100",
		strings.TrimRight(cloudflareBaseURL, "/"),
		url.PathEscape(accountID),
		url.QueryEscape("Text-to-Image"),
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
		return nil, fmt.Errorf("failed to fetch Cloudflare image models: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read Cloudflare image models response: %w", err)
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
		return nil, fmt.Errorf("failed to parse Cloudflare image models: %w", err)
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
