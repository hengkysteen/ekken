package pnode

import (
	"ekken/internal/features/workflow/node"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type RunnerSpec struct {
	Type    string `json:"type,omitempty"`
	Command string `json:"command"`
}

func (r *RunnerSpec) UnmarshalJSON(data []byte) error {
	var command string
	if err := json.Unmarshal(data, &command); err == nil {
		r.Command = command
		return nil
	}

	type runnerSpec RunnerSpec
	var spec runnerSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return fmt.Errorf("invalid runner spec: %w", err)
	}
	*r = RunnerSpec(spec)
	return nil
}

type NodeSpec struct {
	node.Spec
	EventActions   []string `json:"event_actions,omitempty"`
	ConnectorField string   `json:"connector_field,omitempty"`
}

type PluginSpec struct {
	ID              string         `json:"id,omitempty"`
	Label           string         `json:"label,omitempty"`
	Icon            string         `json:"icon,omitempty"`
	ProtocolVersion int            `json:"protocol_version,omitempty"`
	Platforms       []string       `json:"platforms,omitempty"`
	Runner          RunnerSpec     `json:"runner"`
	Node            node.Spec      `json:"node"`
	Nodes           []NodeSpec     `json:"nodes,omitempty"`
	Connector       *ConnectorSpec `json:"connector,omitempty"`
}

func (s PluginSpec) isPersistent() bool {
	return s.ID != "" || s.ProtocolVersion != 0 || len(s.Nodes) > 0 || s.Connector != nil
}

// ExecuteRequest is the request sent to node plugin binaries
type ExecuteRequest struct {
	Kind    string                 `json:"kind"`
	TypeID  string                 `json:"type_id"`
	Config  map[string]interface{} `json:"config"`
	Context ExecuteContext         `json:"context"`
}

// ExecuteContext contains workflow execution context for nodes
type ExecuteContext struct {
	WorkflowID string                 `json:"workflow_id"`
	Iteration  int                    `json:"iteration"`
	Variables  map[string]interface{} `json:"variables"`
}

// ExecuteResponse is the response from node plugin binaries
type ExecuteResponse struct {
	Handle   string                 `json:"handle"`
	Response interface{}            `json:"response"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
	Error    string                 `json:"error,omitempty"`
}

// Executor handles execution of node plugins via external process.
type Executor struct {
	sourcePath  string
	command     string
	execTimeout time.Duration
}

// Handler implements kind.Kind for node plugins.
type Handler struct {
	mu          sync.Mutex
	active      map[string]*service
	execTimeout time.Duration
}
