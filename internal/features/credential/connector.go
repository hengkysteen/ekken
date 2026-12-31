package credential

import (
	"context"
	"sort"
	"strings"
	"sync"
)

type ConnectionType string

const (
	ConnectionTypeQR    ConnectionType = "qr_code"
	ConnectionTypeOAuth ConnectionType = "oauth"
)

type ConnectorSchema struct {
	Provider            string         `json:"provider"`
	Name                string         `json:"name"`
	Description         string         `json:"description"`
	ConnectionType      ConnectionType `json:"connection_type"`
	QrURL               string         `json:"qr_url,omitempty"`
	StatusPollURL       string         `json:"status_poll_url,omitempty"`
	StartURL            string         `json:"start_url,omitempty"`
	PasswordURL         string         `json:"password_url,omitempty"`
	ScanHint            string         `json:"scan_hint,omitempty"`
	ConfirmURL          string         `json:"confirm_url,omitempty"`
	Icon                string         `json:"icon,omitempty"`
	SessionInvalidation bool           `json:"-"`
}

type ConnectorHooks struct {
	OnCancel func(sessionID string) error
	OnDelete func(meta map[string]any) error
}

type ConnectorRegistry struct {
	mu                sync.RWMutex
	connectors        map[string]ConnectorSchema
	hooks             map[string]ConnectorHooks
	services          map[string]*serviceConnector
	invalidateSession func(provider, sessionID string) error
}

func NewConnectorRegistry() *ConnectorRegistry {
	return &ConnectorRegistry{
		connectors: make(map[string]ConnectorSchema),
		hooks:      make(map[string]ConnectorHooks),
		services:   make(map[string]*serviceConnector),
	}
}

var GlobalConnectorRegistry = NewConnectorRegistry()

func (r *ConnectorRegistry) Register(schema ConnectorSchema, hooks ...ConnectorHooks) {
	provider := strings.TrimSpace(schema.Provider)
	if provider == "" {
		return
	}

	schema.Provider = provider

	r.mu.Lock()
	if r.services[provider] != nil {
		r.mu.Unlock()
		return
	}
	r.connectors[provider] = schema
	if len(hooks) > 0 {
		r.hooks[provider] = hooks[0]
	}
	r.mu.Unlock()
}

func (r *ConnectorRegistry) List() []ConnectorSchema {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]ConnectorSchema, 0, len(r.connectors))
	for _, schema := range r.connectors {
		result = append(result, schema)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Provider < result[j].Provider
	})

	return result
}

func (r *ConnectorRegistry) Cancel(provider, sessionID string) error {
	r.mu.RLock()
	hooks, ok := r.hooks[provider]
	r.mu.RUnlock()
	if !ok || hooks.OnCancel == nil {
		return nil
	}
	return hooks.OnCancel(sessionID)
}

func (r *ConnectorRegistry) CleanupCredential(provider string, meta map[string]any) error {
	r.mu.RLock()
	hooks, ok := r.hooks[provider]
	entry := r.services[provider]
	r.mu.RUnlock()
	if entry != nil {
		session, _ := meta["session_id"].(string)
		if !ValidConnectorSession(session) {
			return ErrConnectorCredential
		}
		return entry.call(context.Background(), ConnectorDisconnect, ServiceConnectorRequest{SessionID: session}, nil)
	}
	if !ok || hooks.OnDelete == nil {
		return nil
	}
	return hooks.OnDelete(meta)
}
