package runner

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

	apimodule "ekken/internal/api/module"
	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/workflow"

	"github.com/gin-gonic/gin"
)

type workflowCatalog interface {
	List() ([]workflow.WorkflowFile, error)
	Get(id string) (workflow.Workflow, []byte, error)
}

var (
	catalogMu       sync.RWMutex
	overrideCatalog workflowCatalog
)

func getWorkflowCatalog() workflowCatalog {
	catalogMu.RLock()
	c := overrideCatalog
	catalogMu.RUnlock()
	if c != nil {
		return c
	}
	return workflow.DefaultService()
}

type Module struct{}

func init() {
	apimodule.RegisterModule(&Module{})
}

func (m *Module) Name() string {
	return "runner"
}

func (m *Module) Init(_ *db.DB, _ config.Config) error {
	return nil
}

func (m *Module) RegisterRoutes(api *gin.RouterGroup) {
	h := &APIHandler{}
	api.GET("/runner/workflows", h.ListWorkflows)
	api.GET("/runner/workflows/outputs", h.ListWorkflowOutputs)
}

type APIHandler struct{}

type workflowSelectOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type workflowOutputItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value string `json:"value"`
}

type workflowOutputGroup struct {
	ID        string               `json:"id"`
	Title     string               `json:"title"`
	Badge     string               `json:"badge,omitempty"`
	Status    string               `json:"status,omitempty"`
	EmptyText string               `json:"empty_text,omitempty"`
	Items     []workflowOutputItem `json:"items"`
}

func (h *APIHandler) ListWorkflows(c *gin.Context) {
	svc := getWorkflowCatalog()
	if svc == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "workflow service is not initialized"})
		return
	}

	items, err := svc.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	excludeID := strings.TrimSpace(c.Query("exclude"))
	options := make([]workflowSelectOption, 0, len(items))
	for _, wf := range items {
		id := strings.TrimSpace(wf.ID)
		if id == "" || (excludeID != "" && id == excludeID) {
			continue
		}
		name := strings.TrimSpace(wf.Name)
		label := id
		if name != "" {
			label = fmt.Sprintf("%s (%s)", name, id)
		}
		options = append(options, workflowSelectOption{
			Label: label,
			Value: id,
		})
	}

	c.JSON(http.StatusOK, options)
}

func (h *APIHandler) ListWorkflowOutputs(c *gin.Context) {
	svc := getWorkflowCatalog()
	if svc == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "workflow service is not initialized"})
		return
	}

	ids := parseRequestedIDs(c)
	groups := make([]workflowOutputGroup, 0, len(ids))

	for _, id := range ids {
		wf, _, err := svc.Get(id)
		if err != nil {
			groups = append(groups, workflowOutputGroup{
				ID:        id,
				Title:     id,
				Badge:     "not found / dynamic",
				Status:    "warning",
				EmptyText: fmt.Sprintf("Workflow %q could not be inspected (dynamic or missing).", id),
				Items:     []workflowOutputItem{},
			})
			continue
		}

		items := make([]workflowOutputItem, 0)
		for _, n := range wf.Nodes {
			respVar := normalizeResponseVar(n.Action.ResponseVar)
			if respVar == "" {
				continue
			}
			label := strings.TrimSpace(n.Label)
			if label == "" {
				label = n.Type
			}
			items = append(items, workflowOutputItem{
				ID:    n.ID,
				Label: label,
				Value: respVar,
			})
		}

		title := strings.TrimSpace(wf.Name)
		if title == "" {
			title = id
		}
		badge := fmt.Sprintf("%d vars", len(items))
		if len(items) == 1 {
			badge = "1 var"
		}

		groups = append(groups, workflowOutputGroup{
			ID:     id,
			Title:  title,
			Badge:  badge,
			Status: "info",
			Items:  items,
		})
	}

	c.JSON(http.StatusOK, groups)
}

func normalizeResponseVar(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.TrimPrefix(name, "{{")
	name = strings.TrimSuffix(name, "}}")
	return strings.TrimSpace(name)
}

func parseRequestedIDs(c *gin.Context) []string {
	var rawIDs []string
	if csv := strings.TrimSpace(c.Query("ids")); csv != "" {
		rawIDs = append(rawIDs, strings.Split(csv, ",")...)
	}
	rawIDs = append(rawIDs, c.QueryArray("id")...)

	seen := make(map[string]struct{}, len(rawIDs))
	result := make([]string, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}
