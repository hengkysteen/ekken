package whatsapp

import (
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"ekken/internal/api"

	"github.com/gin-gonic/gin"
)

func TestLocalUIReadsPairingQR(t *testing.T) {
	const session = "local-guard-qr-test"
	manager := GlobalManager
	manager.mu.Lock()
	manager.status[session] = "Pairing"
	manager.qrCodes[session] = "test-pairing-fixture"
	manager.mu.Unlock()
	t.Cleanup(func() {
		manager.mu.Lock()
		delete(manager.status, session)
		delete(manager.qrCodes, session)
		manager.mu.Unlock()
	})

	gin.SetMode(gin.TestMode)
	router := gin.New()
	(&Module{}).RegisterRoutes(router.Group("/api"))
	for _, tt := range []struct {
		referer string
		devPort int
	}{
		{referer: "http://localhost:11245/credentials"},
		{referer: "http://127.0.0.1:5173/credentials", devPort: 5173},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:11245/api/whatsapp/qr?session="+session, nil)
		req.Header.Set("Referer", tt.referer)
		rec := httptest.NewRecorder()
		api.LocalOnly(router, 11245, tt.devPort).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("%s: status=%d, content-type=%s", tt.referer, rec.Code, rec.Header().Get("Content-Type"))
		}
		if _, err := png.Decode(rec.Body); err != nil {
			t.Fatal(err)
		}
	}
}
