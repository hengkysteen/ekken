package module

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"ekken/internal/features/credential"

	"github.com/gin-gonic/gin"
	"github.com/skip2/go-qrcode"
)

func (h *CredentialHandler) StartServiceConnector(c *gin.Context) {
	provider := c.Param("provider")
	_, _, available := credential.GlobalConnectorRegistry.Service(provider)
	if !available {
		c.Status(http.StatusNotFound)
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
	}
	if c.ShouldBindJSON(&req) != nil || !credential.ValidConnectorSession(req.SessionID) {
		connectorError(c, http.StatusBadRequest, "Invalid pairing session")
		return
	}
	h.pairingMu.Lock()
	defer h.pairingMu.Unlock()
	items, err := h.service.List()
	if err != nil {
		connectorError(c, http.StatusInternalServerError, "Could not check connector credentials")
		return
	}
	claimed, complete := connectorSessions(provider, items)
	if slices.Contains(claimed, req.SessionID) {
		connectorError(c, http.StatusConflict, "Pairing session already belongs to a credential")
		return
	}
	params := credential.ServiceConnectorRequest{SessionID: req.SessionID}
	if complete {
		params.ClaimedSessions = &claimed
	}
	h.callServiceConnector(c, credential.ConnectorStart, params, nil)
}

func (h *CredentialHandler) ServiceConnectorStatus(c *gin.Context) {
	var status credential.ServiceConnectorStatus
	if h.callServiceConnector(c, credential.ConnectorStatus, credential.ServiceConnectorRequest{
		SessionID: c.Query("session"),
	}, &status) {
		c.JSON(http.StatusOK, status)
	}
}

func (h *CredentialHandler) ServiceConnectorQR(c *gin.Context) {
	version, err := strconv.Atoi(c.Query("v"))
	if err != nil || version < 1 {
		c.Status(http.StatusNotFound)
		return
	}
	var payload string
	if !h.callServiceConnector(c, credential.ConnectorQR, credential.ServiceConnectorRequest{
		SessionID: c.Query("session"), QRVersion: version,
	}, &payload) {
		return
	}
	if payload == "" {
		c.Status(http.StatusNotFound)
		return
	}
	png, err := qrcode.Encode(payload, qrcode.Medium, 256)
	if err != nil {
		connectorError(c, http.StatusBadGateway, "Invalid connector QR code")
		return
	}
	c.Data(http.StatusOK, "image/png", png)
}

func (h *CredentialHandler) ServiceConnectorPassword(c *gin.Context) {
	schema, _, ok := credential.GlobalConnectorRegistry.Service(c.Param("provider"))
	if !ok || schema.PasswordURL == "" {
		c.Status(http.StatusNotFound)
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Password  string `json:"password"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Password == "" || len(req.Password) > 4096 {
		connectorError(c, http.StatusBadRequest, "Enter your password")
		return
	}
	h.callServiceConnector(c, credential.ConnectorPassword, credential.ServiceConnectorRequest{
		SessionID: req.SessionID, Password: req.Password,
	}, nil)
}

func (h *CredentialHandler) ConfirmServiceConnector(c *gin.Context) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	if c.ShouldBindJSON(&req) != nil {
		connectorError(c, http.StatusBadRequest, "Invalid pairing confirmation")
		return
	}
	params := credential.ServiceConnectorRequest{SessionID: req.SessionID}
	h.callServiceConnector(c, credential.ConnectorConfirm, params, nil)
}

func (h *CredentialHandler) ServiceConnectorOptions(c *gin.Context) {
	session, err := h.service.ResolveConnectorReference(c.Param("provider"), c.Query("credential"))
	if err != nil {
		if errors.Is(err, credential.ErrConnectorCredential) {
			connectorError(c, http.StatusBadRequest, err.Error())
		} else {
			connectorError(c, http.StatusInternalServerError, "Could not resolve connector credential")
		}
		return
	}
	options := make([]credential.ServiceConnectorOption, 0)
	if h.callServiceConnector(c, credential.ConnectorOptions, credential.ServiceConnectorRequest{SessionID: session}, &options) {
		c.JSON(http.StatusOK, options)
	}
}

func (h *CredentialHandler) callServiceConnector(
	c *gin.Context, op credential.ConnectorOperation, req credential.ServiceConnectorRequest, result any,
) bool {
	if !credential.ValidConnectorSession(req.SessionID) {
		connectorError(c, http.StatusBadRequest, "Invalid pairing session")
		return false
	}
	_, call, ok := credential.GlobalConnectorRegistry.Service(c.Param("provider"))
	if !ok {
		c.Status(http.StatusNotFound)
		return false
	}
	c.Header("Cache-Control", "no-store")
	if err := call(c.Request.Context(), op, req, result); err != nil {
		connectorError(c, http.StatusBadGateway, "Connector request failed")
		return false
	}
	if result == nil {
		c.Status(http.StatusAccepted)
	}
	return true
}

func (h *CredentialHandler) ownsSession(provider, session string) (bool, error) {
	items, err := h.service.List()
	if err != nil {
		return false, err
	}
	claimed, _ := connectorSessions(provider, items)
	return slices.Contains(claimed, session), nil
}

// An empty list is proof of absence only when every relevant record was readable.
func connectorSessions(provider string, items []credential.Credential) ([]string, bool) {
	ids := make([]string, 0)
	complete := true
	for _, item := range items {
		if item.Type != "connector" {
			continue
		}
		owner, _ := item.Meta["provider"].(string)
		if owner == "" {
			complete = false
			continue
		}
		if owner != provider {
			continue
		}
		id, _ := item.Meta["session_id"].(string)
		if id == "" {
			complete = false
			continue
		}
		ids = append(ids, id)
	}
	return ids, complete
}

func connectorError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": message})
}
