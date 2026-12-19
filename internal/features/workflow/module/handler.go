package module

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"ekken/internal/api"
	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type WorkflowHandler struct {
	workflows workflow.WorkflowServicer
	runtime   workflow.RuntimeServicer
	sse       workflow.SSEServicer
}

func (h *WorkflowHandler) ListWorkflows(c *gin.Context) {
	items, err := h.workflows.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: items})
}

func (h *WorkflowHandler) GetWorkflow(c *gin.Context) {
	id := c.Param("id")
	wf, raw, err := h.workflows.Get(id)
	if err != nil {
		c.JSON(http.StatusNotFound, api.Response{OK: false, Error: err.Error()})
		return
	}

	if c.Query("raw") == "true" {
		c.Data(http.StatusOK, "application/json", raw)
		return
	}

	c.JSON(http.StatusOK, api.Response{OK: true, Data: wf})
}

func (h *WorkflowHandler) CreateWorkflow(c *gin.Context) {
	var wf workflow.Workflow
	if err := c.ShouldBindJSON(&wf); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}

	item, _, err := h.workflows.Create(wf)
	if err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusCreated, api.Response{OK: true, Data: item})
}

func (h *WorkflowHandler) ValidateWorkflow(c *gin.Context) {
	var wf workflow.Workflow
	if err := c.ShouldBindJSON(&wf); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}

	result := h.workflows.Validate(wf)
	if !result.Valid {
		c.JSON(http.StatusOK, api.Response{OK: false, Error: strings.Join(result.Errors, "\n")})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: result})
}

func (h *WorkflowHandler) UpdateWorkflow(c *gin.Context) {
	id := c.Param("id")
	var wf workflow.Workflow
	if err := c.ShouldBindJSON(&wf); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}

	item, _, err := h.workflows.Update(id, wf)
	if err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: item})
}

func (h *WorkflowHandler) DeleteWorkflow(c *gin.Context) {
	id := c.Param("id")
	if h.runtime != nil && h.runtime.Status(id).Status == "running" {
		c.JSON(http.StatusConflict, api.Response{OK: false, Error: "cannot delete a running workflow; stop it first"})
		return
	}
	if err := h.workflows.Delete(id); err != nil {
		c.JSON(http.StatusInternalServerError, api.Response{OK: false, Error: err.Error()})
		return
	}
	if h.runtime != nil {
		_ = h.runtime.DeleteLogs(id)
	}
	c.JSON(http.StatusOK, api.Response{OK: true})
}

func (h *WorkflowHandler) DeleteAllWorkflows(c *gin.Context) {
	if h.runtime != nil && len(h.runtime.Running()) > 0 {
		c.JSON(http.StatusConflict, api.Response{OK: false, Error: "cannot delete workflows while one or more workflows are running; stop them first"})
		return
	}
	var existing []workflow.WorkflowFile
	if h.runtime != nil {
		existing, _ = h.workflows.List()
	}
	if err := h.workflows.DeleteAll(); err != nil {
		c.JSON(http.StatusInternalServerError, api.Response{OK: false, Error: err.Error()})
		return
	}
	if h.runtime != nil {
		for _, item := range existing {
			_ = h.runtime.DeleteLogs(item.ID)
		}
	}
	c.JSON(http.StatusOK, api.Response{OK: true})
}

func (h *WorkflowHandler) RunWorkflow(c *gin.Context) {
	id := c.Param("id")
	if err := h.runtime.RunByID(id); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true})
}

func (h *WorkflowHandler) RunWorkflowPayload(c *gin.Context) {
	var wf workflow.Workflow
	if err := c.ShouldBindJSON(&wf); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}

	// Validate before running
	result := h.workflows.ValidateForRun(wf)
	if !result.Valid {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: fmt.Sprintf("Workflow validation failed: %v", result.Errors)})
		return
	}

	if err := h.runtime.RunWorkflow(wf); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true})
}

func (h *WorkflowHandler) StopWorkflow(c *gin.Context) {
	id := c.Param("id")
	if err := h.runtime.StopRun(id, c.Query("run_id")); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true})
}

func (h *WorkflowHandler) WorkflowStatus(c *gin.Context) {
	id := c.Param("id")
	status := h.runtime.Status(id)
	c.JSON(http.StatusOK, api.Response{OK: true, Data: status})
}

func (h *WorkflowHandler) WorkflowsStatus(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("X-Accel-Buffering", "no")

	subID, ch := h.sse.SubscribeGlobal()
	defer func() {
		h.sse.UnsubscribeGlobal(subID)
	}()

	// Subscribe before taking the snapshot. The editor shares this HTTP
	// connection with global status, but keeps its own bounded log queue.
	var local <-chan workflow.SSEMessage
	var activity <-chan workflow.NodeActivity
	if id := c.Query("workflow_id"); id != "" {
		localID, events := h.sse.Subscribe(id)
		defer h.sse.Unsubscribe(id, localID)
		local = events
		if c.Query("activity") == "1" {
			updates, unsubscribe := h.runtime.SubscribeActivity(id)
			defer unsubscribe()
			activity = updates
		}
	}
	if c.Query("snapshot") == "1" {
		data, _ := json.Marshal(h.runtime.Snapshots())
		c.SSEvent("status_snapshot", string(data))
	} else {
		for _, r := range h.runtime.Running() {
			data, _ := json.Marshal(r)
			c.SSEvent("status_update", string(data))
		}
	}
	c.Writer.Flush()
	streamEvents(c, ch, local, activity)
}

func (h *WorkflowHandler) WorkflowLogs(c *gin.Context) {
	id := c.Param("id")
	logs := h.runtime.Logs(id)
	c.JSON(http.StatusOK, api.Response{OK: true, Data: logs})
}

func (h *WorkflowHandler) DeleteWorkflowLogs(c *gin.Context) {
	id := c.Param("id")
	if err := h.runtime.DeleteLogs(id); err != nil {
		c.JSON(http.StatusInternalServerError, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true})
}

func (h *WorkflowHandler) WorkflowLogMedia(c *gin.Context) {
	id := c.Param("id")
	mediaID := c.Param("mediaId")
	filePath, mimeType, err := h.runtime.ResolveLogMedia(id, mediaID)
	if err != nil {
		c.JSON(http.StatusNotFound, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.Header("Content-Type", mimeType)
	c.Header("Cache-Control", "private, max-age=3600")
	c.File(filePath)
}

func (h *WorkflowHandler) SSEStream(c *gin.Context) {
	id := c.Param("id")
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("X-Accel-Buffering", "no")

	subID, ch := h.sse.Subscribe(id)
	defer func() {
		h.sse.Unsubscribe(id, subID)
	}()

	// Initial sync: Send current status for this specific workflow
	status := h.runtime.Status(id)
	data, _ := json.Marshal(status)
	c.SSEvent("status_update", string(data))
	c.Writer.Flush()

	streamEvents(c, ch, nil, nil)
}

func streamEvents(c *gin.Context, ch, local <-chan workflow.SSEMessage, activity <-chan workflow.NodeActivity) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	ctx := c.Request.Context()
	send := func(msg workflow.SSEMessage) bool {
		if ctx.Err() != nil {
			return false
		}
		data, err := json.Marshal(msg.Data)
		if err != nil {
			return false
		}
		c.SSEvent(msg.Type, string(data))
		c.Writer.Flush()
		return ctx.Err() == nil
	}

	c.Stream(func(io.Writer) bool {
		select {
		case msg, ok := <-ch:
			return ok && msg.Deliver(send)
		case update := <-activity:
			return send(workflow.SSEMessage{Type: "node_activity", Data: update})
		case msg, ok := <-local:
			return ok && msg.Deliver(func(event workflow.SSEMessage) bool {
				// Status already comes from the global subscription.
				return event.Type == "status_update" || send(event)
			})
		case <-ticker.C:
			c.SSEvent("ping", "{}")
			return true
		case <-ctx.Done():
			return false
		}
	})
}

func (h *WorkflowHandler) NodeCatalog(c *gin.Context) {
	regs := node.GlobalRegistry.AllSpecsForPlatform(runtime.GOOS)
	c.JSON(http.StatusOK, api.Response{OK: true, Data: regs})
}

func (h *WorkflowHandler) BuiltinVariables(c *gin.Context) {
	c.JSON(http.StatusOK, api.Response{OK: true, Data: node.BuiltinVariableSpecs()})
}
