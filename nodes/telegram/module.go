package telegram

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"ekken/internal/api"
	apimodule "ekken/internal/api/module"
	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/credential"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
	"github.com/skip2/go-qrcode"
)

const provider = "telegram"
const icon = "https://www.svgrepo.com/show/325679/telegram.svg"

var sessionIDPattern = regexp.MustCompile(`^conn_[a-f0-9]{32}$`)

type Module struct {
	manager *manager
}

var module = &Module{}

func init() {
	apimodule.RegisterModule(module)
}

func (m *Module) Name() string { return provider }

func (m *Module) Init(database *db.DB, cfg config.Config) error {
	apiID, apiHash := loadTelegramApp(cfg.Mode)
	store := &sessionStore{db: database.Conn()}
	if apiID > 0 && apiHash != "" {
		var err error
		store, err = newSessionStore(database, cfg.DataDir)
		if err != nil {
			return err
		}
	}
	manager := newManager(apiID, apiHash, store)
	m.manager = manager
	credential.GlobalConnectorRegistry.Register(credential.ConnectorSchema{
		Provider: provider, Name: "Telegram", Icon: icon,
		Description:    "Connect your Telegram account with a QR code.",
		ConnectionType: credential.ConnectionTypeQR,
		StartURL:       "/api/telegram/start", QrURL: "/api/telegram/qr",
		StatusPollURL: "/api/telegram/status", PasswordURL: "/api/telegram/password",
	}, credential.ConnectorHooks{
		OnCancel: func(id string) error {
			return manager.remove(id, true)
		},
		OnDelete: func(meta map[string]any) error {
			id, _ := meta["session_id"].(string)
			return manager.remove(id, false)
		},
	})
	return nil
}

func (m *Module) RegisterRoutes(r *gin.RouterGroup) {
	t := r.Group("/telegram")
	t.POST("/start", api.RequireJSON, m.start)
	t.GET("/status", m.status)
	t.GET("/qr", m.qr)
	t.POST("/password", api.RequireJSON, m.password)
	t.GET("/chats", m.chats)
}

func (m *Module) start(c *gin.Context) {
	var req struct {
		SessionID string `json:"session_id"`
		Reconnect string `json:"reconnect"`
	}
	if c.ShouldBindJSON(&req) != nil || !sessionIDPattern.MatchString(req.SessionID) ||
		(req.Reconnect != "" && !sessionIDPattern.MatchString(req.Reconnect)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Telegram session"})
		return
	}
	if err := m.manager.startPairing(c.Request.Context(), req.SessionID, req.Reconnect); err != nil {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, errConfig):
			code = http.StatusServiceUnavailable
		case errors.Is(err, errReconnect), errors.Is(err, errAccountConnected):
			code = http.StatusConflict
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusAccepted)
}

func (m *Module) status(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	p := m.manager.pairing(c.Query("session"))
	if p == nil {
		c.JSON(http.StatusOK, pairingStatus{State: "Failed", Error: "Telegram pairing expired. Start a new session."})
		return
	}
	status, _ := p.snapshot()
	c.JSON(http.StatusOK, status)
}

func (m *Module) qr(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	p := m.manager.pairing(c.Query("session"))
	if p == nil {
		c.Status(http.StatusNotFound)
		return
	}
	ver, _ := strconv.Atoi(c.Query("v"))
	status, qr := p.snapshot()
	if qr == "" || ver != status.QRVersion {
		c.Status(http.StatusNotFound)
		return
	}
	png, err := qrcode.Encode(qr, qrcode.Medium, 256)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Data(http.StatusOK, "image/png", png)
}

func (m *Module) password(c *gin.Context) {
	var req struct {
		SessionID string `json:"session_id"`
		Password  string `json:"password"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter your Telegram password"})
		return
	}
	p := m.manager.pairing(req.SessionID)
	if p == nil || !p.submitPassword(req.Password) {
		c.JSON(http.StatusConflict, gin.H{"error": "Telegram is no longer waiting for this password"})
		return
	}
	c.Status(http.StatusAccepted)
}

func (m *Module) chats(c *gin.Context) {
	id := node.ParseTemplate(c.Query("session"), nil)
	if !sessionIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Select a Telegram credential"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	account, err := m.manager.account(ctx, id)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	chats, err := account.chats(ctx, 100)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": telegramError(err).Error()})
		return
	}
	c.JSON(http.StatusOK, chats)
}
