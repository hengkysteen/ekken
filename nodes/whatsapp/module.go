package whatsapp

import (
	apimodule "ekken/internal/api/module"
	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/credential"

	"github.com/gin-gonic/gin"
)

type Module struct{}

func init() {
	apimodule.RegisterModule(&Module{})
}

func (m *Module) Name() string {
	return "whatsapp"
}

func (m *Module) Init(database *db.DB, cfg config.Config) error {
	credential.GlobalConnectorRegistry.Register(credential.ConnectorSchema{
		Provider:       "whatsapp",
		Name:           "WhatsApp",
		Description:    "Connect your account with a QR code.",
		ConnectionType: credential.ConnectionTypeQR,
		QrURL:          "/api/whatsapp/qr",
		StatusPollURL:  "/api/whatsapp/status",
		Icon:           "https://cdn.jsdelivr.net/gh/glincker/thesvg@main/public/icons/whatsapp/mono.svg",
	}, credential.ConnectorHooks{
		OnCancel: func(sessionID string) error {
			if sessionID == "" {
				return nil
			}
			return GlobalManager.Disconnect(sessionID)
		},
	})

	err := GlobalManager.Init(cfg.DataDir)
	if err != nil {
		return err
	}
	GlobalManager.ScanAndReconnect()

	credential.DeleteConnectorHook = func(meta map[string]any) error {
		sessionID, _ := meta["session_id"].(string)
		if sessionID == "" {
			return nil
		}
		return GlobalManager.Disconnect(sessionID)
	}

	return nil
}

func (m *Module) RegisterRoutes(api *gin.RouterGroup) {
	h := &APIHandler{}
	g := api.Group("/whatsapp")
	{
		g.GET("/status", h.GetStatus)
		g.GET("/qr", h.GetQR)
		g.GET("/groups", h.ListGroups)
		g.POST("/disconnect", h.Disconnect)
	}
}
