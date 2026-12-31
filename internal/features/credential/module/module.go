package module

import (
	localapi "ekken/internal/api"
	"ekken/internal/api/module"
	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/credential"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type CredentialModule struct {
	service credential.Servicer
}

func NewModule() *CredentialModule {
	return &CredentialModule{}
}

func init() {
	module.RegisterModule(NewModule())
}

func (m *CredentialModule) Name() string {
	return "credential"
}

func (m *CredentialModule) Init(database *db.DB, cfg config.Config) error {
	repo, err := credential.NewRepository(database)
	if err != nil {
		return err
	}
	m.service = credential.New(repo)
	credential.GlobalConnectorRegistry.SetSessionInvalidator(repo.DeleteConnectorSession)

	// Register global resolver for node templates
	node.CredentialResolver = m.service.GetValueByKey
	node.ConnectorResolver = m.service.ResolveConnectorReference

	return nil
}

func (m *CredentialModule) RegisterRoutes(api *gin.RouterGroup) {
	h := &CredentialHandler{service: m.service}

	creds := api.Group("/credentials")
	{
		creds.GET("", h.ListCredentials)
		creds.POST("", localapi.RequireJSON, h.CreateCredential)
		creds.GET("/connectors", h.ListConnectors)
		creds.POST("/connectors/on_cancel", localapi.RequireJSON, h.OnConnectorCancel)
		creds.POST("/connectors/service/:provider/start", localapi.RequireJSON, h.StartServiceConnector)
		creds.GET("/connectors/service/:provider/status", h.ServiceConnectorStatus)
		creds.GET("/connectors/service/:provider/qr", h.ServiceConnectorQR)
		creds.POST("/connectors/service/:provider/password", localapi.RequireJSON, h.ServiceConnectorPassword)
		creds.POST("/connectors/service/:provider/confirm", localapi.RequireJSON, h.ConfirmServiceConnector)
		creds.GET("/connectors/service/:provider/options", h.ServiceConnectorOptions)
		creds.GET("/:id", h.GetCredential)
		creds.PUT("/:id", localapi.RequireJSON, h.UpdateCredential)
		creds.DELETE("/:id", h.DeleteCredential)
	}
}
