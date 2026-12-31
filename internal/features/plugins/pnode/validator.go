package pnode

import (
	"ekken/internal/features/plugins/kind"
	"ekken/internal/features/workflow/node"
	"encoding/json"
	"fmt"
	"regexp"
	"runtime"
	"slices"
)

var serviceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func decodePluginSpec(plugin kind.Plugin) (PluginSpec, error) {
	if len(plugin.Spec) == 0 {
		return PluginSpec{}, fmt.Errorf("plugin.spec is required")
	}

	var wrapped struct {
		ID              string          `json:"id,omitempty"`
		Label           string          `json:"label,omitempty"`
		Icon            string          `json:"icon,omitempty"`
		ProtocolVersion int             `json:"protocol_version,omitempty"`
		Platforms       []string        `json:"platforms,omitempty"`
		Runner          RunnerSpec      `json:"runner"`
		Node            json.RawMessage `json:"node"`
		Nodes           []NodeSpec      `json:"nodes,omitempty"`
		Connector       *ConnectorSpec  `json:"connector,omitempty"`
	}
	if err := json.Unmarshal(plugin.Spec, &wrapped); err != nil {
		return PluginSpec{}, fmt.Errorf("failed to unmarshal node plugin spec: %w", err)
	}

	if wrapped.ID != "" || wrapped.ProtocolVersion != 0 || len(wrapped.Nodes) > 0 || wrapped.Connector != nil {
		return PluginSpec{
			ID:              wrapped.ID,
			Label:           wrapped.Label,
			Icon:            wrapped.Icon,
			ProtocolVersion: wrapped.ProtocolVersion,
			Platforms:       wrapped.Platforms,
			Runner:          wrapped.Runner,
			Nodes:           wrapped.Nodes,
			Connector:       wrapped.Connector,
		}, nil
	}

	if len(wrapped.Node) > 0 {
		var nodeSpec node.Spec
		if err := json.Unmarshal(wrapped.Node, &nodeSpec); err != nil {
			return PluginSpec{}, fmt.Errorf("failed to unmarshal spec.node: %w", err)
		}
		if len(wrapped.Platforms) > 0 {
			// Only legacy manifests use the node-level OS filter.
			nodeSpec.Platforms = nil
		}
		return PluginSpec{
			Platforms: wrapped.Platforms,
			Runner:    wrapped.Runner,
			Node:      nodeSpec,
		}, nil
	}

	var legacyNodeSpec node.Spec
	if err := json.Unmarshal(plugin.Spec, &legacyNodeSpec); err != nil {
		return PluginSpec{}, fmt.Errorf("failed to unmarshal spec.node: %w", err)
	}
	return PluginSpec{Node: legacyNodeSpec}, nil
}

func validatePersistentManifest(plugin kind.Plugin, spec PluginSpec) error {
	if !serviceIDPattern.MatchString(spec.ID) {
		return fmt.Errorf("invalid plugin node id %q", spec.ID)
	}
	if plugin.ID != "" && spec.ID != plugin.ID {
		return fmt.Errorf("plugin node id %q does not match %q", spec.ID, plugin.ID)
	}
	if spec.Label == "" {
		return fmt.Errorf("plugin node label is required")
	}
	if spec.ProtocolVersion != protocolVersion {
		return fmt.Errorf("unsupported plugin node protocol version %d", spec.ProtocolVersion)
	}
	if _, err := kind.ResolveCommand(plugin.SourcePath, spec.Runner.Command); err != nil {
		return err
	}
	if len(spec.Nodes) == 0 {
		return fmt.Errorf("plugin node must declare at least one node")
	}
	if spec.Connector != nil && spec.Connector.Name == "" {
		return fmt.Errorf("plugin node connector name is required")
	}
	nodeTypes := make(map[string]bool, len(spec.Nodes))
	for _, n := range spec.Nodes {
		if err := ValidateNodeSpec(n.Spec); err != nil {
			return err
		}
		if nodeTypes[n.Type] {
			return fmt.Errorf("plugin node declares node %q twice", n.Type)
		}
		nodeTypes[n.Type] = true
		if n.ConnectorField != "" && spec.Connector == nil {
			return fmt.Errorf("node %q declares a credential field without a connector", n.Type)
		}
		actions := make(map[string]bool, len(n.Actions))
		for _, action := range n.Actions {
			if action.Type == "" || actions[action.Type] {
				return fmt.Errorf("invalid or duplicate action %q for node %q", action.Type, n.Type)
			}
			actions[action.Type] = true
			if n.ConnectorField != "" {
				hasField := func(field node.NodeField) bool {
					return field.Key == n.ConnectorField && field.Type == "string" && field.Required
				}
				if !slices.ContainsFunc(n.GlobalFields, hasField) && !slices.ContainsFunc(action.Fields, hasField) {
					return fmt.Errorf("node %q action %q requires a string credential field %q", n.Type, action.Type, n.ConnectorField)
				}
			}
		}
		for _, action := range n.EventActions {
			if !actions[action] {
				return fmt.Errorf("unknown event action %q for node %q", action, n.Type)
			}
		}
	}
	return nil
}

// ValidateManifest validates a node plugin envelope.
func ValidateManifest(plugin kind.Plugin) error {
	spec, err := decodePluginSpec(plugin)
	if err != nil {
		return err
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	if len(spec.Platforms) > 0 && !slices.Contains(spec.Platforms, platform) {
		return fmt.Errorf("plugin node does not support %s", platform)
	}
	if spec.isPersistent() {
		return validatePersistentManifest(plugin, spec)
	}
	if spec.Runner.Command == "" {
		return fmt.Errorf("plugin.spec.runner.command is required")
	}
	return ValidateNodeSpec(spec.Node)
}

func ValidateNodeSpec(nodeDef node.Spec) error {
	if nodeDef.Type == "" {
		return fmt.Errorf("plugin.node.type is required")
	}
	if nodeDef.Label == "" {
		return fmt.Errorf("plugin node '%s' label is required", nodeDef.Type)
	}
	if len(nodeDef.Tags) == 0 {
		return fmt.Errorf("plugin node '%s' tags are required", nodeDef.Type)
	}
	if len(nodeDef.Actions) == 0 {
		return fmt.Errorf("plugin node '%s': must have at least one action", nodeDef.Type)
	}
	for _, action := range nodeDef.Actions {
		if err := validateNodeFields(nodeDef.Type, action.Fields); err != nil {
			return err
		}
		if err := validateLayout(nodeDef.Type, action.Fields, action.AutoLayout); err != nil {
			return err
		}
	}
	if len(nodeDef.GlobalFields) > 0 {
		if err := validateNodeFields(nodeDef.Type, nodeDef.GlobalFields); err != nil {
			return err
		}
	}
	if err := validateNodeOutputs(nodeDef.Type, nodeDef.OutputHandles); err != nil {
		return err
	}
	return nil
}

func validateNodeFields(nodeType string, fields []node.NodeField) error {
	validTypes := map[string]bool{
		"string":  true,
		"number":  true,
		"boolean": true,
		"json":    true,
		"array":   true,
	}
	seenKeys := make(map[string]bool)
	for i, field := range fields {
		if field.Key == "" {
			return fmt.Errorf("plugin node '%s' field[%d]: key is required", nodeType, i)
		}
		if seenKeys[field.Key] {
			return fmt.Errorf("plugin node '%s': duplicate field key '%s'", nodeType, field.Key)
		}
		seenKeys[field.Key] = true
		if field.Type == "" {
			return fmt.Errorf("plugin node '%s' field '%s': type is required", nodeType, field.Key)
		}
		if !validTypes[field.Type] {
			return fmt.Errorf("plugin node '%s' field '%s': invalid type '%s' (must be one of: string, number, boolean, json, array)", nodeType, field.Key, field.Type)
		}
		if field.Label == "" {
			return fmt.Errorf("plugin node '%s' field '%s': label is required", nodeType, field.Key)
		}
	}
	return nil
}

func validateNodeOutputs(nodeType string, outputs []string) error {
	if len(outputs) == 0 {
		return fmt.Errorf("plugin node '%s': must have at least one output", nodeType)
	}
	seen := make(map[string]bool)
	for i, output := range outputs {
		if output == "" {
			return fmt.Errorf("plugin node '%s' output[%d]: must not be empty string", nodeType, i)
		}
		if seen[output] {
			return fmt.Errorf("plugin node '%s': duplicate output '%s'", nodeType, output)
		}
		seen[output] = true
	}
	return nil
}

var validLayoutComponents = map[string]bool{
	"input":        true,
	"number":       true,
	"number-s1":    true,
	"number-s2":    true,
	"switch":       true,
	"select":       true,
	"textarea":     true,
	"radio":        true,
	"slider":       true,
	"jsonEditor":   true,
	"color_picker": true,
	"colorPicker":  true,
	"datePicker":   true,
	"timePicker":   true,
	"text":         true,
	"file_picker":  true,
}

func validateLayout(nodeType string, fields []node.NodeField, layout [][]node.AutoLayout) error {
	if len(layout) == 0 {
		return nil
	}

	fieldKeys := make(map[string]bool)
	for _, f := range fields {
		fieldKeys[f.Key] = true
	}

	for rowIdx, row := range layout {
		if len(row) == 0 {
			return fmt.Errorf("plugin node '%s' layout row[%d]: must not be empty", nodeType, rowIdx)
		}
		for colIdx, item := range row {
			if item.Key == "" {
				return fmt.Errorf("plugin node '%s' layout[%d][%d]: key is required", nodeType, rowIdx, colIdx)
			}
			if !fieldKeys[item.Key] {
				return fmt.Errorf("plugin node '%s' layout[%d][%d]: unknown field key '%s'", nodeType, rowIdx, colIdx, item.Key)
			}
			if item.Flex < 1 {
				return fmt.Errorf("plugin node '%s' layout[%d][%d]: flex must be >= 1", nodeType, rowIdx, colIdx)
			}
			if item.Component != "" {
				if !validLayoutComponents[item.Component] {
					return fmt.Errorf("plugin node '%s' layout[%d][%d]: invalid component '%s'", nodeType, rowIdx, colIdx, item.Component)
				}
			}
		}
	}
	return nil
}
