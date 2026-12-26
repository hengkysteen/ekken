package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalOnly(t *testing.T) {
	tests := []struct {
		name, method, host, path, origin, referer, fetchSite string
		devPort, want                                        int
	}{
		{name: "native local read", method: "GET", host: "127.0.0.1:11245", want: 204},
		{name: "IPv6 local", method: "POST", host: "[::1]:11245", origin: "http://[::1]:11245", want: 204},
		{name: "same origin write", method: "POST", origin: "http://localhost:11245", want: 204},
		{name: "wrong port", method: "GET", host: "localhost:9999", want: 403},
		{name: "foreign host", method: "GET", host: "outside.example:11245", want: 403},
		{name: "foreign origin", method: "GET", origin: "https://outside.example", want: 403},
		{name: "opaque origin", method: "GET", origin: "null", want: 403},
		{name: "trusted referer", method: "POST", referer: "http://localhost:11245/workflows/one", want: 204},
		{name: "no origin or referer on write", method: "DELETE", want: 403},
		{name: "cross site browser read without origin", method: "GET", fetchSite: "cross-site", want: 403},
		{name: "same site only browser read", method: "GET", fetchSite: "same-site", want: 403},
		{name: "dev proxy origin", method: "POST", devPort: 5173, origin: "http://localhost:5173", want: 204},
		{name: "custom dev origin", method: "POST", devPort: 5200, origin: "http://127.0.0.1:5200", want: 204},
		{name: "dev origin disabled in production", method: "POST", origin: "http://localhost:5173", want: 403},
		{name: "webhook native client uses node secret", method: "POST", path: "/api/webhook/example", want: 204},
		{name: "webhook rejects foreign browser origin", method: "POST", path: "/api/webhook/example", origin: "https://outside.example", want: 403},
		{name: "webhook exception scoped to its route", method: "POST", path: "/api/webhook/../workflows/run", want: 403},
		{name: "opening local UI from a link", method: "GET", path: "/", referer: "https://outside.example/docs", want: 204},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host, endpoint := tt.host, tt.path
			if host == "" {
				host = "localhost:11245"
			}
			if endpoint == "" {
				endpoint = "/api/workflows"
			}
			req := httptest.NewRequest(tt.method, "http://"+host+endpoint, nil)
			for name, value := range map[string]string{"Origin": tt.origin, "Referer": tt.referer, "Sec-Fetch-Site": tt.fetchSite} {
				if value != "" {
					req.Header.Set(name, value)
				}
			}
			called := false
			handler := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				called = true
				w.WriteHeader(http.StatusNoContent)
			}), 11245, tt.devPort)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.want || called != (tt.want == http.StatusNoContent) {
				t.Fatalf("status = %d, handler called = %v, want status %d", rec.Code, called, tt.want)
			}
		})
	}
}
