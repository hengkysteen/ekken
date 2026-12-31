package pnode

import (
	"ekken/internal/features/credential"
	"ekken/internal/features/plugins/kind"
	"ekken/internal/features/workflow/node"
	"encoding/json"
	"fmt"
	"time"
)

// NewKind creates a new node kind handler (for registration).
func NewKind(execTimeout time.Duration) kind.Kind {
	return NewHandler(execTimeout)
}

// NewHandler creates a new node kind handler.
func NewHandler(execTimeout time.Duration) *Handler {
	return &Handler{
		active:      make(map[string]*service),
		execTimeout: execTimeout,
	}
}

// Inspect returns the workflow node type or package identity represented by this plugin.
func (h *Handler) Inspect(plugin kind.Plugin) (kind.Descriptor, error) {
	spec, err := decodePluginSpec(plugin)
	if err != nil {
		return kind.Descriptor{}, err
	}
	if spec.isPersistent() {
		if !serviceIDPattern.MatchString(spec.ID) {
			return kind.Descriptor{}, fmt.Errorf("invalid plugin node id %q", spec.ID)
		}
		if plugin.ID != "" && spec.ID != plugin.ID {
			return kind.Descriptor{}, fmt.Errorf("plugin node id %q does not match %q", spec.ID, plugin.ID)
		}
		if spec.Label == "" {
			return kind.Descriptor{}, fmt.Errorf("plugin node label is required")
		}
		return kind.Descriptor{ID: spec.ID, Label: spec.Label}, nil
	}
	if err := ValidateNodeSpec(spec.Node); err != nil {
		return kind.Descriptor{}, err
	}
	return kind.Descriptor{
		ID:    spec.Node.Type,
		Label: spec.Node.Label,
	}, nil
}

// Validate validates a node plugin manifest.
func (h *Handler) Validate(plugin kind.Plugin) error {
	return ValidateManifest(plugin)
}

// CheckCatalog validates optional protocol_version metadata for node catalog entries.
func (h *Handler) CheckCatalog(metadata json.RawMessage) error {
	if len(metadata) == 0 {
		return nil
	}
	var entry struct {
		ProtocolVersion *int `json:"protocol_version"`
	}
	if err := json.Unmarshal(metadata, &entry); err != nil {
		return nil
	}
	if entry.ProtocolVersion != nil && *entry.ProtocolVersion != protocolVersion {
		return fmt.Errorf("unsupported plugin node protocol version %d", *entry.ProtocolVersion)
	}
	return nil
}

// Enable registers a node plugin with the global node registry.
func (h *Handler) Enable(plugin kind.Plugin) error {
	if err := h.Validate(plugin); err != nil {
		return err
	}

	spec, err := decodePluginSpec(plugin)
	if err != nil {
		return err
	}

	if spec.isPersistent() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.active[spec.ID] != nil {
			return fmt.Errorf("plugin node %q is already enabled", spec.ID)
		}

		s := &service{plugin: plugin, spec: spec}
		registrations := make([]node.NodeRegistration, 0, len(spec.Nodes))
		for _, n := range spec.Nodes {
			registrations = append(registrations, node.NodeRegistration{
				Spec: n.Spec,
				ExecutorFactory: func(action node.Action) node.NodeExecutor {
					return &serviceExecutor{service: s, spec: n, action: action, timeout: h.execTimeout}
				},
			})
		}
		if spec.Connector != nil {
			unregister, err := credential.GlobalConnectorRegistry.RegisterService(spec.Connector.schema(spec.ID), s.connectorCall(h.execTimeout))
			if err != nil {
				return err
			}
			s.unregisterConnector = unregister
		}
		if err := node.GlobalRegistry.RegisterPluginNodes(registrations); err != nil {
			if s.unregisterConnector != nil {
				s.unregisterConnector()
				s.close()
			}
			return err
		}
		h.active[spec.ID] = s
		return nil
	}

	executor := NewExecutor(spec.Runner.Command, h.execTimeout)
	executor.SetSourcePath(plugin.SourcePath)
	return node.GlobalRegistry.RegisterPluginNodes([]node.NodeRegistration{{
		Spec:            spec.Node,
		ExecutorFactory: h.createExecutorFactory(spec.Node.Type, executor),
	}})
}

// Disable removes a node plugin from the global registry and stops any persistent runner.
func (h *Handler) Disable(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if s := h.active[id]; s != nil {
		types := make([]string, 0, len(s.spec.Nodes))
		for _, n := range s.spec.Nodes {
			types = append(types, n.Type)
		}
		node.GlobalRegistry.UnregisterPluginNodes(types)
		if s.unregisterConnector != nil {
			s.unregisterConnector()
		}
		s.close()
		delete(h.active, id)
		return nil
	}

	node.GlobalRegistry.Unregister(id)
	return nil
}

// createExecutorFactory creates a factory function for node executors.
func (h *Handler) createExecutorFactory(nodeType string, executor kind.Executor) node.NodeExecutorFactory {
	return func(action node.Action) node.NodeExecutor {
		config := make(map[string]interface{})
		for _, f := range action.Fields {
			val := f.Value
			if val == nil {
				val = f.Default
			}
			config[f.Key] = val
		}
		config["action"] = action.Label

		return &PluginProcessExecutor{
			executor: executor.(*Executor),
			nodeType: nodeType,
			config:   config,
		}
	}
}
