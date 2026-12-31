package plugins

import (
	"ekken/internal/logger"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Load loads all plugins from the plugin directory.
func (m *Manager) Load() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return fmt.Errorf("plugin manager is closed")
	}

	logger.Info("Loading plugins", "dir", m.pluginDir)
	if err := m.fs.MkdirAll(m.pluginDir, 0o755); err != nil {
		return err
	}

	// Load state from plugin_state.json
	state := m.loadState()

	// Unregister all existing plugins
	for pluginID, plugin := range m.plugins {
		handler := m.handler(plugin.manifest.Kind)
		if handler != nil && plugin.status == "enabled" {
			handler.Disable(pluginID)
		}
	}
	m.plugins = make(map[string]*runtimePlugin)

	manifestPaths, err := m.pluginManifestPaths()
	if err != nil {
		return err
	}

	for _, manifestPath := range manifestPaths {
		plugin := m.loadPlugin(manifestPath)

		handler := m.handler(plugin.manifest.Kind)

		var pluginID string
		if handler != nil {
			kindPlugin := plugin.kindPlugin("")
			if descriptor, err := handler.Inspect(kindPlugin); err == nil {
				pluginID = descriptor.ID
			}
		}

		if pluginID == "" {
			pluginID = filepath.Base(filepath.Dir(manifestPath))
		}

		if _, exists := m.plugins[pluginID]; exists {
			logger.Error("Duplicate plugin id", "id", pluginID, "path", manifestPath)
			continue
		}
		m.plugins[pluginID] = plugin

		// Register only when the plugin is enabled in state.
		entry, exists := state.Plugins[pluginID]
		isEnabled := !exists || entry.Enabled

		if isEnabled && plugin.status == "enabled" {
			if handler != nil {
				if err := handler.Enable(m.runtimeEnvelope(plugin, pluginID)); err != nil {
					logger.Error("Failed to enable plugin", "id", pluginID, "error", err)
					plugin.status = "error"
					plugin.reason = fmt.Sprintf("enable failed: %v", err)
					m.plugins[pluginID] = plugin
				} else {
					logger.Info("Plugin registered", "id", pluginID, "kind", plugin.manifest.Kind)
				}
			}
		} else if !isEnabled {
			plugin.status = "disabled"
			m.plugins[pluginID] = plugin
		}

		// Initialize state if this plugin has no entry yet.
		if !exists {
			if state.Plugins == nil {
				state.Plugins = make(map[string]PluginStateEntry)
			}
			state.Plugins[pluginID] = PluginStateEntry{Enabled: true}
		}
	}

	return m.saveState(state)
}

func (m *Manager) pluginManifestPaths() ([]string, error) {
	patterns := []string{
		filepath.Join(m.pluginDir, "*", "plugin.json"),
		filepath.Join(m.pluginDir, "*", "*", "plugin.json"),
	}

	seen := make(map[string]bool)
	var manifestPaths []string
	for _, pattern := range patterns {
		matches, err := m.fs.Glob(pattern)
		if err != nil {
			return nil, err
		}
		for _, match := range matches {
			if seen[match] {
				continue
			}
			seen[match] = true
			manifestPaths = append(manifestPaths, match)
		}
	}
	sort.Strings(manifestPaths)
	return manifestPaths, nil
}

func (m *Manager) loadState() PluginsState {
	statePath := filepath.Join(m.pluginDir, "plugin_state.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		return PluginsState{Plugins: make(map[string]PluginStateEntry)}
	}

	var state PluginsState
	if err := json.Unmarshal(data, &state); err != nil {
		return PluginsState{Plugins: make(map[string]PluginStateEntry)}
	}
	if state.Plugins == nil {
		state.Plugins = make(map[string]PluginStateEntry)
	}
	return state
}

func (m *Manager) saveState(state PluginsState) error {
	statePath := filepath.Join(m.pluginDir, "plugin_state.json")
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode plugin state: %w", err)
	}
	file, err := os.CreateTemp(m.pluginDir, ".plugin-state-*")
	if err != nil {
		return fmt.Errorf("create temporary plugin state: %w", err)
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write plugin state: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close plugin state: %w", err)
	}
	if err := os.Rename(file.Name(), statePath); err != nil {
		return fmt.Errorf("replace plugin state: %w", err)
	}
	return nil
}

func (m *Manager) loadPlugin(manifestPath string) *runtimePlugin {
	sourcePath := filepath.Dir(manifestPath)
	plugin := &runtimePlugin{
		sourcePath:   sourcePath,
		manifestPath: manifestPath,
		status:       "error",
	}
	raw, err := m.fs.ReadFile(manifestPath)
	if err != nil {
		plugin.manifest = Manifest{}
		plugin.reason = err.Error()
		return plugin
	}

	if err := json.Unmarshal(raw, &plugin.manifest); err != nil {
		plugin.manifest = Manifest{}
		plugin.reason = fmt.Sprintf("invalid manifest JSON: %v", err)
		return plugin
	}

	if plugin.manifest.Source == "" {
		plugin.manifest.Source = SourceLocal
	}

	// Common validation
	if err := validateManifest(plugin.manifest); err != nil {
		plugin.reason = err.Error()
		logger.Error("Plugin validation failed", "path", manifestPath, "error", err)
		return plugin
	}

	// Kind-specific validation
	handler := m.handler(plugin.manifest.Kind)
	if handler == nil {
		plugin.reason = fmt.Sprintf("unsupported plugin kind: %s", plugin.manifest.Kind)
		return plugin
	}

	if err := handler.Validate(plugin.kindPlugin("")); err != nil {
		plugin.reason = err.Error()
		logger.Error("Plugin validation failed", "path", manifestPath, "error", err)
		return plugin
	}

	plugin.status = "enabled"
	return plugin
}
