package server

import (
	"net/http"
	"strings"
)

// uiPolicy lets the UI load only what GateKeep serves. Styles use inline SVG images.
const uiPolicy = "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// guard limits the UI and its API to GateKeep's own address.
// The Host check stops DNS rebinding. The Origin check stops other pages,
// including pages served from another local port. /mcp has its own rules.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", uiPolicy)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")

		api := r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
		own := dropDefaultPort(strings.TrimPrefix(s.url, "http://"))
		host := dropDefaultPort(strings.ToLower(r.Host))
		if host != own {
			// One address means one origin, so send localhost to the real one.
			if !api && safeMethod(r.Method) && host == strings.Replace(own, "127.0.0.1", "localhost", 1) {
				http.Redirect(w, r, s.url+r.URL.RequestURI(), http.StatusTemporaryRedirect)
				return
			}
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "host is not allowed"})
			return
		}
		if api && !s.apiOriginAllowed(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "origin is not allowed"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// apiOriginAllowed requires GateKeep's own origin on every write.
// Browsers leave Origin out of same-origin reads, so a read may omit it.
func (s *Server) apiOriginAllowed(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return safeMethod(r.Method)
	}
	return len(origins) == 1 && dropDefaultPort(strings.ToLower(origins[0])) == dropDefaultPort(s.url)
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

func dropDefaultPort(address string) string {
	return strings.TrimSuffix(address, ":80")
}
