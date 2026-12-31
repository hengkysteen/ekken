package credential

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type ConnectorOperation string

const (
	ConnectorStart      ConnectorOperation = "start"
	ConnectorStatus     ConnectorOperation = "status"
	ConnectorQR         ConnectorOperation = "qr"
	ConnectorPassword   ConnectorOperation = "password"
	ConnectorConfirm    ConnectorOperation = "confirm"
	ConnectorCancel     ConnectorOperation = "cancel"
	ConnectorDisconnect ConnectorOperation = "disconnect"
	ConnectorOptions    ConnectorOperation = "options"
)

var (
	ErrServiceConnectorUnavailable = errors.New("service connector unavailable")
	ErrConnectorCredential         = errors.New("select a credential for this connector")
	ErrConnectorSessionInvalidated = errors.New("connector session ended and its credential was removed; pair a new credential")
	connectorSessionPattern        = regexp.MustCompile(`^conn_[a-f0-9]{32}$`)
)

func ValidConnectorSession(id string) bool {
	return connectorSessionPattern.MatchString(id)
}

type ServiceConnectorRequest struct {
	SessionID       string    `json:"session_id"`
	Password        string    `json:"password,omitempty"`
	QRVersion       int       `json:"qr_version,omitempty"`
	ClaimedSessions *[]string `json:"claimed_sessions,omitempty"`
}

type ServiceConnectorStatus struct {
	State     string `json:"status"`
	Error     string `json:"error,omitempty"`
	QRVersion int    `json:"qr_version,omitempty"`
	Account   string `json:"account,omitempty"`
}

type ServiceConnectorOption struct {
	Value    string `json:"value"`
	Label    string `json:"label,omitempty"`
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
}

type ServiceConnectorCall func(context.Context, ConnectorOperation, ServiceConnectorRequest, any) error

type serviceConnector struct {
	call ServiceConnectorCall
}

// RegisterService reserves the provider for the installed service until the
// returned function releases it.
func (r *ConnectorRegistry) RegisterService(schema ConnectorSchema, call ServiceConnectorCall) (func(), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	provider := schema.Provider
	if _, exists := r.connectors[provider]; exists {
		return nil, fmt.Errorf("connector provider %q is already registered", provider)
	}
	entry := &serviceConnector{call: call}
	r.connectors[provider] = schema
	r.services[provider] = entry
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.services[provider] == entry {
			delete(r.services, provider)
			delete(r.connectors, provider)
		}
	}, nil
}

func (r *ConnectorRegistry) Service(provider string) (ConnectorSchema, ServiceConnectorCall, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry := r.services[provider]
	if entry == nil {
		return ConnectorSchema{}, nil, false
	}
	return r.connectors[provider], entry.call, true
}

func (r *ConnectorRegistry) SetSessionInvalidator(invalidate func(provider, sessionID string) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.invalidateSession = invalidate
}

// InvalidateSession deletes the credential for a session the service has already ended.
func (r *ConnectorRegistry) InvalidateSession(provider, sessionID string) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.services[provider] == nil || !r.connectors[provider].SessionInvalidation || r.invalidateSession == nil {
		return ErrServiceConnectorUnavailable
	}
	if sessionID == "" || len(sessionID) > 128 {
		return ErrConnectorCredential
	}
	return r.invalidateSession(provider, sessionID)
}

// ResolveConnectorReference resolves metadata for the selected connector.
// It never decrypts API keys or accepts a session ID supplied in a workflow.
func (s *Service) ResolveConnectorReference(provider, reference string) (string, error) {
	key, ok := strings.CutPrefix(strings.TrimSpace(reference), "{{")
	if !ok {
		return "", ErrConnectorCredential
	}
	key, ok = strings.CutSuffix(key, "}}")
	if !ok {
		return "", ErrConnectorCredential
	}
	key = strings.TrimSpace(key)
	if !strings.HasPrefix(key, "cred.") {
		return "", ErrConnectorCredential
	}

	item, err := s.db.GetCredentialIdentityByKey(key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrConnectorCredential
	}
	if err != nil {
		return "", err
	}
	var identity struct {
		Provider  string `json:"provider"`
		SessionID string `json:"session_id"`
	}
	if item.Type == "connector" && json.Unmarshal([]byte(item.Meta), &identity) == nil &&
		identity.Provider == provider && ValidConnectorSession(identity.SessionID) {
		return identity.SessionID, nil
	}
	return "", ErrConnectorCredential
}
