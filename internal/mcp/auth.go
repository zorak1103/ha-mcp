package mcp

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

// AuthTokenHeader is the request header that carries the endpoint token. It is separate from
// Authorization, which carries the Home Assistant token.
const AuthTokenHeader = "X-HA-MCP-Token" //nolint:gosec // G101: header name, not a credential

// SetAuthToken sets the token clients must send in AuthTokenHeader. Empty disables endpoint
// authentication. Call it before Start.
func (s *Server) SetAuthToken(token string) {
	s.authTokenHash = nil
	if token != "" {
		hash := sha256.Sum256([]byte(token))
		s.authTokenHash = hash[:]
	}
}

// authMiddleware rejects requests without the endpoint token when one is configured. It covers
// every MCP method, including initialize and tools/list; only /health is exempt.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.authTokenHash == nil || r.URL.Path == "/health" || s.validAuthToken(r) {
			next.ServeHTTP(w, r)
			return
		}
		s.logger.Warn("Rejected request: missing or invalid "+AuthTokenHeader+" header", "remote_addr", r.RemoteAddr)
		// No WWW-Authenticate header: there is no registered scheme for this header, and a Bearer
		// challenge could send MCP clients into OAuth discovery.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","error":{"code":-32401,"message":"missing or invalid ` + AuthTokenHeader + ` header"},"id":null}`))
	})
}

// validAuthToken compares hashes, so neither the content nor the length of the token affects timing.
func (s *Server) validAuthToken(r *http.Request) bool {
	values := r.Header.Values(AuthTokenHeader)
	if len(values) != 1 {
		return false
	}
	hash := sha256.Sum256([]byte(values[0]))
	return subtle.ConstantTimeCompare(hash[:], s.authTokenHash) == 1
}
