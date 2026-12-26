package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// LocalOnly restricts the local HTTP listener to loopback authorities and trusted browser origins.
func LocalOnly(next http.Handler, port, devUIPort int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath := path.Clean(r.URL.Path)
		isAPI := requestPath == "/api" || strings.HasPrefix(requestPath, "/api/")
		if !hasLoopbackAuthority(r.Host, port) || (isAPI && !allowsLocalRequest(r, requestPath, devUIPort)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(Response{OK: false, Error: "API request is outside the trusted local origins"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hasLoopbackAuthority(authority string, port int) bool {
	host, suppliedPort, err := net.SplitHostPort(authority)
	if err != nil {
		if port != 80 {
			return false
		}
		host = authority
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		} else if strings.ContainsAny(host, "[]:") {
			return false
		}
		suppliedPort = "80"
	}
	if suppliedPort != strconv.Itoa(port) {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || (err == nil && ip.Unmap().IsLoopback())
}

func allowsLocalRequest(r *http.Request, requestPath string, devUIPort int) bool {
	trusted := func(origin string) bool {
		if strings.EqualFold(origin, "http://"+r.Host) {
			return true
		}
		authority, ok := strings.CutPrefix(origin, "http://")
		return devUIPort > 0 && ok && hasLoopbackAuthority(authority, devUIPort)
	}

	if origins := r.Header.Values("Origin"); len(origins) != 0 {
		return len(origins) == 1 && trusted(origins[0])
	}
	if referers := r.Header.Values("Referer"); len(referers) != 0 {
		if len(referers) != 1 {
			return false
		}
		referer, err := url.Parse(referers[0])
		return err == nil && referer.User == nil && trusted(referer.Scheme+"://"+referer.Host)
	}

	fetchSite := r.Header.Get("Sec-Fetch-Site")
	switch fetchSite {
	case "cross-site", "same-site":
		return false
	}

	// Native webhook clients authenticate in the node handler with its secret.
	if id, ok := strings.CutPrefix(requestPath, "/api/webhook/"); ok && !strings.Contains(id, "/") {
		return true
	}
	// Fetching an image from this route can start a WhatsApp pairing session.
	if requestPath == "/api/whatsapp/qr" {
		return fetchSite == "same-origin"
	}
	return r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
}
