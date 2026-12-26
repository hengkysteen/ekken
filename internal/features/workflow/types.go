package workflow

import (
	"time"

	"ekken/internal/features/workflow/node"
)

// Workflow represents a complete automation graph consisting of nodes and edges.
type Workflow struct {
	ID            string                   `json:"id"`                  // Unique identifier for the workflow
	Name          string                   `json:"name"`                // Human-readable name
	CreatedBy     string                   `json:"created_by"`          // User who created the workflow
	CreatedAt     time.Time                `json:"created_at"`          // Timestamp of creation
	UpdatedAt     time.Time                `json:"updated_at"`          // Timestamp of last update
	Nodes         []node.Node              `json:"nodes"`               // List of nodes in the workflow
	Edges         []node.Edge              `json:"edges,omitempty"`     // List of connections between nodes
	Positions     map[string]node.Position `json:"positions,omitempty"` // UI positions of nodes on the canvas
	MaxIterations int                      `json:"max_iterations,omitempty"`
}

// WorkflowFile represents a summary of a workflow for listing.
type WorkflowFile struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	NodeCount int        `json:"nodeCount"`
	Status    string     `json:"status"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
}

// LogMedia describes a renderable media or document attachment captured for a log entry.
type LogMedia struct {
	Kind string `json:"kind"` // "image", "video", "audio", "pdf", "csv"
	Mime string `json:"mime"`
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
	Path string `json:"path,omitempty"`
}

// LogEntry represents a single log line from a workflow run.
type LogEntry struct {
	RunID   string    `json:"run_id,omitempty"`
	Seq     int64     `json:"seq,omitempty"`
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
	Raw     string    `json:"raw,omitempty"`
	Media   *LogMedia `json:"media,omitempty"`
}

// WorkflowRunStatus represents the real-time execution state of a workflow.
type WorkflowRunStatus struct {
	RunID      string     `json:"run_id,omitempty"`
	Seq        int64      `json:"seq,omitempty"`
	ID         string     `json:"id"`
	Name       string     `json:"name,omitempty"`
	Status     string     `json:"status"`
	Iteration  int        `json:"iteration"`
	LastNode   string     `json:"last_node"`
	LastUpdate time.Time  `json:"last_update"`
	LastRunAt  *time.Time `json:"last_run_at,omitempty"`
}

type SSEMessage struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`

	logRange logRange
	backlog  *subscriber
}

var ()
