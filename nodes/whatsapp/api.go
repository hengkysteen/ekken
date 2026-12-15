package whatsapp

import (
	"context"
	"net/http"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
	"github.com/skip2/go-qrcode"
)

type APIHandler struct{}

func (h *APIHandler) GetStatus(c *gin.Context) {
	session := c.Query("session")
	if session == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session query parameter is required"})
		return
	}

	status, qr := GlobalManager.GetStatus(session)
	if status == "" {
		status = "Disconnected"
	}
	c.JSON(http.StatusOK, gin.H{
		"status": status,
		"has_qr": qr != "",
	})
}

func (h *APIHandler) GetQR(c *gin.Context) {
	session := c.Query("session")
	if session == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session query parameter is required"})
		return
	}

	status, qr := GlobalManager.GetStatus(session)
	if status == "" || status == "Disconnected" {
		_, err := GlobalManager.StartPairing(session)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		// Poll for QR code to be generated (max 3 seconds)
		for i := 0; i < 30; i++ {
			time.Sleep(100 * time.Millisecond)
			status, qr = GlobalManager.GetStatus(session)
			if qr != "" {
				break
			}
		}
	}

	if qr == "" {
		if status == "Connected" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "WhatsApp already connected"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "No QR code available. Status is: " + status})
		}
		return
	}

	png, err := qrcode.Encode(qr, qrcode.Medium, 256)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate QR code PNG"})
		return
	}

	c.Data(http.StatusOK, "image/png", png)
}

func (h *APIHandler) Disconnect(c *gin.Context) {
	session := c.Query("session")
	if session == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session query parameter is required"})
		return
	}

	err := GlobalManager.Disconnect(session)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "Disconnected"})
}

func (h *APIHandler) ListGroups(c *gin.Context) {
	session := c.Query("session")
	if session == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session query parameter is required"})
		return
	}

	sessionID := node.ParseTemplate(session, nil)
	if sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session must resolve to a valid WhatsApp session ID"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	groups, err := GlobalManager.ListGroups(ctx, sessionID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, groups)
}
