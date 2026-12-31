package node

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

const DefaultSpecVersion = "1.0.0"

// NodeProvider defines the interface required by the engine to resolve nodes.
type NodeProvider interface {
	GetExecutor(nodeType string, action Action) NodeExecutor
	GetSpec(nodeType string) (Spec, bool)
}

type Registry struct {
	mu               sync.RWMutex
	specRegistry     map[string]Spec
	executorRegistry map[string]NodeExecutorFactory
}

func NewRegistry() *Registry {
	return &Registry{
		specRegistry:     make(map[string]Spec),
		executorRegistry: make(map[string]NodeExecutorFactory),
	}
}

// GlobalRegistry is the default registry used by built-in nodes.
var GlobalRegistry = NewRegistry()

func (r *Registry) Register(reg NodeRegistration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.register(reg)
}

// RegisterPluginNodes publishes a plugin's nodes together if all types are free.
func (r *Registry) RegisterPluginNodes(registrations []NodeRegistration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := make(map[string]bool, len(registrations))
	for _, reg := range registrations {
		if _, exists := r.specRegistry[reg.Type]; exists || seen[reg.Type] {
			return fmt.Errorf("node type %q is already registered", reg.Type)
		}
		seen[reg.Type] = true
	}
	for _, reg := range registrations {
		r.register(reg)
	}
	return nil
}

func (r *Registry) register(reg NodeRegistration) {
	spec := reg.Spec
	if strings.TrimSpace(spec.Version) == "" {
		spec.Version = DefaultSpecVersion
	}

	// Auto-fill ResponseVar for actions that have HasResponse
	for i, action := range spec.Actions {
		if action.HasResponse && action.ResponseVar == "" {
			spec.Actions[i].ResponseVar = fmt.Sprintf("%s.%s_", spec.Type, action.Type)
		}
	}

	r.specRegistry[spec.Type] = spec

	if reg.ExecutorFactory != nil {
		r.executorRegistry[spec.Type] = reg.ExecutorFactory
	}
}

func (r *Registry) Unregister(nodeType string) {
	r.UnregisterPluginNodes([]string{nodeType})
}

func (r *Registry) UnregisterPluginNodes(types []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, nodeType := range types {
		delete(r.specRegistry, nodeType)
		delete(r.executorRegistry, nodeType)
	}
}

func (r *Registry) GetSpec(nodeType string) (Spec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.specRegistry[nodeType]
	return spec, ok
}

func (r *Registry) AllSpecs() []Spec {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]Spec, 0, len(r.specRegistry))
	for _, spec := range r.specRegistry {
		result = append(result, spec)
	}

	sort.Slice(result, func(i, j int) bool {
		tagI := ""
		if len(result[i].Tags) > 0 {
			tagI = result[i].Tags[0]
		}
		tagJ := ""
		if len(result[j].Tags) > 0 {
			tagJ = result[j].Tags[0]
		}

		if tagI != tagJ {
			return tagI < tagJ
		}
		if result[i].Label != result[j].Label {
			return result[i].Label < result[j].Label
		}
		return result[i].Type < result[j].Type
	})

	return result
}

func (r *Registry) AllSpecsForPlatform(goos string) []Spec {
	specs := r.AllSpecs()
	result := specs[:0]
	for _, spec := range specs {
		if IsPlatformSupported(spec.Platforms, goos) {
			result = append(result, spec)
		}
	}
	return result
}

func IsPlatformSupported(platforms []string, goos string) bool {
	if len(platforms) == 0 {
		return true
	}
	for _, platform := range platforms {
		if platform == goos {
			return true
		}
	}
	return false
}

func (r *Registry) GetExecutor(nodeType string, action Action) NodeExecutor {
	r.mu.RLock()
	factory, ok := r.executorRegistry[nodeType]
	r.mu.RUnlock()

	if !ok {
		return nil
	}
	return factory(action)
}
