package mcp

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxLoggedOriginLen caps the client-controlled Origin value in log lines.
const maxLoggedOriginLen = 200

// loggedOrigin shortens and quotes the client-controlled value so it cannot forge log fields.
func loggedOrigin(origin string) string {
	return strconv.Quote(origin[:min(len(origin), maxLoggedOriginLen)])
}

// normalizeOrigin brings a configured origin into the form browsers send: lower case, no
// trailing slash, no default port. It refuses entries that are not scheme://host[:port].
// That includes "null", which any website can send from a sandboxed iframe.
func normalizeOrigin(origin string) (string, bool) {
	origin = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(origin), "/"))
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" || strings.Contains(u.Host, "*") {
		return "", false
	}
	if origin != u.Scheme+"://"+u.Host {
		return "", false // user info, path, query or fragment
	}
	switch u.Scheme {
	case "http":
		origin = strings.TrimSuffix(origin, ":80")
	case "https":
		origin = strings.TrimSuffix(origin, ":443")
	}
	return origin, true
}

// isLoopbackOrigin reports whether origin is an http(s) page served from this machine.
func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && isLoopbackHost(u.Hostname())
}

// originAllowed reports whether a browser page with this origin may talk to the endpoint.
func (s *Server) originAllowed(origin string) bool {
	if _, ok := s.allowedOrigins[strings.ToLower(origin)]; ok {
		return true
	}
	return isLoopbackOrigin(origin)
}

// originMiddleware rejects requests from web pages that are neither local nor allowlisted.
// Without it any website the user visits could send blind writes to the endpoint. It also stops
// DNS rebinding, because a POST still carries the attacker's origin. Browsers omit Origin on
// same-origin GET, so a future GET route would need a Host check too (handleMCP is POST only).
// Requests without an Origin header (normal MCP clients) pass, and /health is exempt.
func (s *Server) originMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		for _, origin := range r.Header.Values("Origin") {
			if s.originAllowed(origin) {
				continue
			}
			s.logger.Warn("Rejected browser request: origin not allowed (see server.allowed_origins)",
				"origin", loggedOrigin(origin), "remote_addr", r.RemoteAddr)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","error":{"code":-32403,"message":"origin not allowed"},"id":null}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
