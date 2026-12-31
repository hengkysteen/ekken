package pnode

import (
	"context"
	"time"

	"ekken/internal/features/credential"
)

type ConnectorSpec struct {
	Name                string `json:"name"`
	Description         string `json:"description,omitempty"`
	Icon                string `json:"icon,omitempty"`
	ScanHint            string `json:"scan_hint,omitempty"`
	Password            bool   `json:"password,omitempty"`
	SessionInvalidation bool   `json:"session_invalidation,omitempty"`
}

func (c ConnectorSpec) schema(provider string) credential.ConnectorSchema {
	base := "/api/credentials/connectors/service/" + provider
	schema := credential.ConnectorSchema{
		Provider: provider, Name: c.Name, Description: c.Description, Icon: c.Icon,
		ScanHint:       c.ScanHint,
		ConnectionType: credential.ConnectionTypeQR,
		StartURL:       base + "/start", StatusPollURL: base + "/status",
		QrURL: base + "/qr", ConfirmURL: base + "/confirm",
		SessionInvalidation: c.SessionInvalidation,
	}
	if c.Password {
		schema.PasswordURL = base + "/password"
	}
	return schema
}

func (s *service) invalidateConnectorSession(sessionID string) error {
	return credential.GlobalConnectorRegistry.InvalidateSession(s.spec.ID, sessionID)
}

func (s *service) connectorCall(timeout time.Duration) credential.ServiceConnectorCall {
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	return func(ctx context.Context, op credential.ConnectorOperation, req credential.ServiceConnectorRequest, result any) error {
		callTimeout := timeout
		if op == credential.ConnectorOptions && callTimeout < 30*time.Second {
			callTimeout = 30 * time.Second
		}
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		return s.call(ctx, "connector."+string(op), req, result)
	}
}
