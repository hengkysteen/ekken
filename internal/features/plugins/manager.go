package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"ekken/internal/features/plugins/kind"
)

// Manager manages plugin lifecycle and execution.
type Manager struct {
	appVersion  string
	pluginDir   string
	execTimeout time.Duration
	fs          FileSystem
	mu          sync.RWMutex
	plugins     map[string]*runtimePlugin
	handlers    map[string]kind.Kind
	closed      bool
}

// NewManager creates a new plugin manager.
func NewManager(appVersion, pluginDir string, execTimeout time.Duration) *Manager {
	if execTimeout <= 0 {
		execTimeout = 60 * time.Second
	}

	return &Manager{
		appVersion:  normalizeVersion(appVersion),
		pluginDir:   pluginDir,
		execTimeout: execTimeout,
		fs:          osFS{},
		plugins:     make(map[string]*runtimePlugin),
		handlers:    make(map[string]kind.Kind),
	}
}

// SetFileSystem sets a custom filesystem implementation (for testing).
func (m *Manager) SetFileSystem(fs FileSystem) {
	m.fs = fs
}

// List returns summaries of all loaded plugins.
func (m *Manager) List() []PluginList {
	m.mu.RLock()
	defer m.mu.RUnlock()

	summaries := make([]PluginList, 0, len(m.plugins))
	for id, plugin := range m.plugins {
		var iconStr string
		if len(plugin.manifest.Spec) > 0 {
			var spec struct {
				Icon string `json:"icon"`
				Node struct {
					Icon string `json:"icon"`
				} `json:"node"`
				Provider struct {
					Icon string `json:"icon"`
				} `json:"provider"`
			}
			_ = json.Unmarshal(plugin.manifest.Spec, &spec)

			if spec.Icon != "" {
				iconStr = spec.Icon
			} else if spec.Node.Icon != "" {
				iconStr = spec.Node.Icon
			} else if spec.Provider.Icon != "" {
				iconStr = spec.Provider.Icon
			}
		}

		summaries = append(summaries, PluginList{
			ID:          id,
			Icon:        iconStr,
			Manifest:    plugin.manifest,
			SourcePath:  plugin.sourcePath,
			Status:      plugin.status,
			Reason:      plugin.reason,
			IsInstalled: true,
			IsEnabled:   plugin.status == "enabled",
		})
	}

	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].ID < summaries[j].ID
	})

	return summaries
}

// Manage enables or disables a plugin.
func (m *Manager) Manage(id string, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("plugin manager is closed")
	}

	plugin, exists := m.plugins[id]
	if !exists {
		return fmt.Errorf("plugin not found: %s", id)
	}

	state := m.loadState()
	if state.Plugins == nil {
		state.Plugins = make(map[string]PluginStateEntry)
	}
	previousEntry, hadEntry := state.Plugins[id]
	restoreState := func() error {
		if hadEntry {
			state.Plugins[id] = previousEntry
		} else {
			delete(state.Plugins, id)
		}
		return m.saveState(state)
	}

	switch action {
	case "enable":
		if plugin.status == "enabled" {
			return nil
		}
		handler := m.handler(plugin.manifest.Kind)
		if handler == nil {
			return fmt.Errorf("unsupported plugin kind: %s", plugin.manifest.Kind)
		}

		kindPlugin := plugin.kindPlugin(id)
		if err := handler.Validate(kindPlugin); err != nil {
			return fmt.Errorf("validation failed: %w", err)
		}
		state.Plugins[id] = PluginStateEntry{Enabled: true}
		if err := m.saveState(state); err != nil {
			return err
		}
		if err := handler.Enable(m.runtimeEnvelope(plugin, id)); err != nil {
			return errors.Join(fmt.Errorf("failed to enable plugin: %w", err), restoreState())
		}

		plugin.status = "enabled"
		plugin.reason = ""
		m.plugins[id] = plugin

	case "disable":
		handler := m.handler(plugin.manifest.Kind)
		state.Plugins[id] = PluginStateEntry{Enabled: false}
		if err := m.saveState(state); err != nil {
			return err
		}
		if handler != nil && plugin.status == "enabled" {
			if err := handler.Disable(id); err != nil {
				return errors.Join(fmt.Errorf("failed to disable plugin: %w", err), restoreState())
			}
		}

		plugin.status = "disabled"
		m.plugins[id] = plugin

	default:
		return fmt.Errorf("unknown action: %s", action)
	}

	return nil
}

func (m *Manager) Uninstall(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("plugin manager is closed")
	}

	pluginID, plugin, exists := m.findPluginLocked(id)
	if !exists {
		return fmt.Errorf("plugin not found: %s", id)
	}

	handler := m.handler(plugin.manifest.Kind)
	if handler != nil && plugin.status == "enabled" {
		if err := handler.Disable(pluginID); err != nil {
			return fmt.Errorf("failed to disable plugin: %w", err)
		}
	}

	plugin.status = "disabled"
	if err := os.RemoveAll(plugin.sourcePath); err != nil {
		return err
	}

	state := m.loadState()
	delete(state.Plugins, pluginID)
	delete(m.plugins, pluginID)
	return m.saveState(state)
}

func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	var errs []error
	for id, plugin := range m.plugins {
		if plugin.status != "enabled" {
			continue
		}
		if err := m.handler(plugin.manifest.Kind).Disable(id); err != nil {
			errs = append(errs, fmt.Errorf("disable plugin %q: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) findPluginLocked(id string) (string, *runtimePlugin, bool) {
	if plugin, exists := m.plugins[id]; exists {
		return id, plugin, true
	}
	for pluginID, plugin := range m.plugins {
		if filepath.Base(plugin.sourcePath) == id {
			return pluginID, plugin, true
		}
	}
	return "", nil, false
}

// handler is called with the manager lock held.
func (m *Manager) handler(name string) kind.Kind {
	if handler := m.handlers[name]; handler != nil {
		return handler
	}
	handler := kind.GetHandler(name, kind.Config{ExecTimeout: m.execTimeout})
	if handler != nil {
		m.handlers[name] = handler
	}
	return handler
}

func (m *Manager) runtimeEnvelope(plugin *runtimePlugin, id string) kind.Plugin {
	envelope := plugin.kindPlugin(id)
	envelope.DataPath = filepath.Join(m.pluginDir, ".data", id)
	return envelope
}
