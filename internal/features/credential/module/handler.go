package module

import (
	"database/sql"
	"errors"
	"net/http"
	"sync"

	"ekken/internal/api"
	"ekken/internal/features/credential"

	"github.com/gin-gonic/gin"
)

type CredentialHandler struct {
	service   credential.Servicer
	pairingMu sync.Mutex
}

type connectorCancelRequest struct {
	Provider  string `json:"provider"`
	SessionID string `json:"session_id"`
}

// ListCredentials returns all credentials (value field excluded).
func (h *CredentialHandler) ListCredentials(c *gin.Context) {
	items, err := h.service.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: items})
}

// ListConnectors returns all registered credential connector schemas.
func (h *CredentialHandler) ListConnectors(c *gin.Context) {
	c.JSON(http.StatusOK, api.Response{OK: true, Data: credential.GlobalConnectorRegistry.List()})
}

// OnConnectorCancel cancels an unfinished connector pairing session.
func (h *CredentialHandler) OnConnectorCancel(c *gin.Context) {
	var req connectorCancelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	if req.Provider == "" {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: "provider is required"})
		return
	}
	if req.SessionID == "" {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: "session_id is required"})
		return
	}

	if _, call, ok := credential.GlobalConnectorRegistry.Service(req.Provider); ok {
		h.pairingMu.Lock()
		defer h.pairingMu.Unlock()
		if !credential.ValidConnectorSession(req.SessionID) {
			connectorError(c, http.StatusBadRequest, "Invalid pairing session")
			return
		}
		claimed, err := h.ownsSession(req.Provider, req.SessionID)
		if err != nil {
			connectorError(c, http.StatusInternalServerError, "Could not check credential")
			return
		}
		if !claimed {
			if err := call(c.Request.Context(), credential.ConnectorCancel, credential.ServiceConnectorRequest{SessionID: req.SessionID}, nil); err != nil {
				connectorError(c, http.StatusBadGateway, "Could not cancel pairing")
				return
			}
		}
	} else if err := credential.GlobalConnectorRegistry.Cancel(req.Provider, req.SessionID); err != nil {
		c.JSON(http.StatusInternalServerError, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: gin.H{"cancelled": true}})
}

// GetCredential returns a single credential by ID including the decrypted value.
func (h *CredentialHandler) GetCredential(c *gin.Context) {
	item, err := h.service.Get(c.Param("id"))
	if err != nil {
		code := http.StatusInternalServerError
		if isNotFound(err) {
			code = http.StatusNotFound
		}
		c.JSON(code, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: item})
}

// CreateCredential stores a new credential with the value encrypted at rest.
func (h *CredentialHandler) CreateCredential(c *gin.Context) {
	var req credential.Credential
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	provider, _ := req.Meta["provider"].(string)
	session, _ := req.Meta["session_id"].(string)
	var statusAfterSave credential.ServiceConnectorCall
	if req.Type == "connector" && provider != "" {
		if schema, call, ok := credential.GlobalConnectorRegistry.Service(provider); ok {
			h.pairingMu.Lock()
			defer h.pairingMu.Unlock()
			if !credential.ValidConnectorSession(session) || req.Value != session {
				connectorError(c, http.StatusBadRequest, "Invalid connector credential")
				return
			}
			claimed, err := h.ownsSession(provider, session)
			if err != nil {
				connectorError(c, http.StatusInternalServerError, "Could not check credential")
				return
			}
			if claimed {
				connectorError(c, http.StatusConflict, "This session is already linked")
				return
			}
			var status credential.ServiceConnectorStatus
			err = call(c.Request.Context(), credential.ConnectorStatus, credential.ServiceConnectorRequest{SessionID: session}, &status)
			if status.State == "LoggedOut" {
				connectorError(c, http.StatusConflict, "Connector session ended; pair a new credential")
				return
			}
			if err != nil || status.State != "Connected" {
				connectorError(c, http.StatusConflict, "Confirm the connector pairing before saving")
				return
			}
			if schema.SessionInvalidation {
				statusAfterSave = call
			}
		}
	}
	item, err := h.service.Create(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	if statusAfterSave != nil {
		// A logout can arrive between the pairing check and the database insert.
		var status credential.ServiceConnectorStatus
		if err := statusAfterSave(c.Request.Context(), credential.ConnectorStatus, credential.ServiceConnectorRequest{SessionID: session}, &status); err == nil && status.State == "LoggedOut" {
			if err := credential.GlobalConnectorRegistry.InvalidateSession(provider, session); err != nil {
				connectorError(c, http.StatusInternalServerError, "Could not remove the ended connector session")
				return
			}
			connectorError(c, http.StatusConflict, credential.ErrConnectorSessionInvalidated.Error())
			return
		}
	}
	// Return without the plaintext value for security
	item.Value = ""
	c.JSON(http.StatusCreated, api.Response{OK: true, Data: item})
}

// UpdateCredential replaces the fields of an existing credential.
func (h *CredentialHandler) UpdateCredential(c *gin.Context) {
	var req credential.Credential
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, api.Response{OK: false, Error: err.Error()})
		return
	}
	existing, err := h.service.Get(c.Param("id"))
	if err != nil {
		code := http.StatusInternalServerError
		if isNotFound(err) {
			code = http.StatusNotFound
		}
		connectorError(c, code, err.Error())
		return
	}
	oldProvider, _ := existing.Meta["provider"].(string)
	newProvider, _ := req.Meta["provider"].(string)
	_, _, oldService := credential.GlobalConnectorRegistry.Service(oldProvider)
	_, _, newService := credential.GlobalConnectorRegistry.Service(newProvider)
	oldSession, _ := existing.Meta["session_id"].(string)
	newSession, _ := req.Meta["session_id"].(string)
	if (existing.Type == "connector" && oldService || req.Type == "connector" && newService) &&
		(existing.Type != req.Type || oldProvider != newProvider ||
			oldSession != newSession || existing.Value != req.Value) {
		connectorError(c, http.StatusBadRequest, "Use App Connector to replace a linked account")
		return
	}
	item, err := h.service.Update(c.Param("id"), req)
	if err != nil {
		code := http.StatusBadRequest
		if isNotFound(err) {
			code = http.StatusNotFound
		}
		c.JSON(code, api.Response{OK: false, Error: err.Error()})
		return
	}
	item.Value = ""
	c.JSON(http.StatusOK, api.Response{OK: true, Data: item})
}

// DeleteCredential removes a credential by ID.
func (h *CredentialHandler) DeleteCredential(c *gin.Context) {
	if err := h.service.Delete(c.Param("id")); err != nil {
		code := http.StatusInternalServerError
		if isNotFound(err) {
			code = http.StatusNotFound
		}
		c.JSON(code, api.Response{OK: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, api.Response{OK: true, Data: gin.H{"deleted": c.Param("id")}})
}

func isNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
