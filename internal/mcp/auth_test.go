package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/logging"
)

const testAuthToken = "endpoint-token-0123456789"

// serveWithAuth sends a request through the full middleware chain of a server that has a default
// client and the given endpoint token.
func serveWithAuth(t *testing.T, authToken, method, path, body string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logging.New(logging.LevelOff))
	s.SetAuthToken(authToken)

	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	for name, values := range header {
		req.Header[http.CanonicalHeaderKey(name)] = values
	}
	w := httptest.NewRecorder()
	s.HTTPServer().Handler.ServeHTTP(w, req)
	return w
}

func TestAuth_LogOmitsTokens(t *testing.T) {
	// Not parallel: replaces os.Stdout, which logging.New captures.
	const wrong = "wrong-token-0123456789"
	logFile, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatalf("creating log file: %v", err)
	}
	defer func() { _ = logFile.Close() }()
	origOut := os.Stdout
	os.Stdout = logFile
	logger := logging.New(logging.LevelTrace)
	os.Stdout = origOut

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, logger)
	s.SetAuthToken(testAuthToken)
	for _, token := range []string{wrong, testAuthToken} {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(rpcBody(MethodPing)))
		req.Header.Set(AuthTokenHeader, token)
		s.HTTPServer().Handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	out, err := os.ReadFile(logFile.Name())
	if err != nil {
		t.Fatalf("reading log: %v", err)
	}
	if !strings.Contains(string(out), "Rejected request") {
		t.Fatalf("rejection was not logged: %s", out)
	}
	if strings.Contains(string(out), wrong) || strings.Contains(string(out), testAuthToken) {
		t.Errorf("log contains a token: %s", out)
	}
}

func rpcBody(method string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"` + method + `"}`
}

func TestAuth_TokenHeader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		authToken string
		header    http.Header
		want      int
	}{
		{name: "auth off, no header", authToken: "", want: http.StatusOK},
		{name: "auth off, header ignored", authToken: "", header: http.Header{AuthTokenHeader: {"anything"}}, want: http.StatusOK},
		{name: "correct token", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {testAuthToken}}, want: http.StatusOK},

		{name: "missing header", authToken: testAuthToken, want: http.StatusUnauthorized},
		{name: "empty header", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {""}}, want: http.StatusUnauthorized},
		{name: "wrong token of same length", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {"endpoint-token-012345678X"}}, want: http.StatusUnauthorized},
		{name: "prefix of token", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {testAuthToken[:10]}}, want: http.StatusUnauthorized},
		{name: "token with suffix", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {testAuthToken + "x"}}, want: http.StatusUnauthorized},
		{name: "other case", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {strings.ToUpper(testAuthToken)}}, want: http.StatusUnauthorized},
		{name: "correct and wrong header", authToken: testAuthToken, header: http.Header{AuthTokenHeader: {testAuthToken, "wrong"}}, want: http.StatusUnauthorized},
		{name: "endpoint token as bearer token", authToken: testAuthToken, header: http.Header{"Authorization": {"Bearer " + testAuthToken}}, want: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := serveWithAuth(t, tt.authToken, http.MethodPost, "/", rpcBody(MethodPing), tt.header)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body.String())
			}
		})
	}
}

func TestAuth_CoversEveryMethodAndPath(t *testing.T) {
	t.Parallel()

	for _, method := range []string{MethodInitialize, MethodPing, MethodToolsList, MethodToolsCall, MethodResourcesList, MethodResourcesRead} {
		w := serveWithAuth(t, testAuthToken, http.MethodPost, "/", rpcBody(method), nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", method, w.Code)
		}
	}
	for _, path := range []string{"/health/", "/other"} {
		w := serveWithAuth(t, testAuthToken, http.MethodPost, path, rpcBody(MethodPing), nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", path, w.Code)
		}
	}
	if w := serveWithAuth(t, testAuthToken, http.MethodGet, "/", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("GET: status = %d, want 401", w.Code)
	}
}

func TestAuth_HealthExempt(t *testing.T) {
	t.Parallel()

	if w := serveWithAuth(t, testAuthToken, http.MethodGet, "/health", "", nil); w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestAuth_ForeignOriginStillRejected(t *testing.T) {
	t.Parallel()

	w := serveWithAuth(t, testAuthToken, http.MethodPost, "/", rpcBody(MethodPing), http.Header{
		AuthTokenHeader: {testAuthToken},
		"Origin":        {"https://evil.example"},
	})
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", w.Code)
	}
}

func TestAuth_RejectionIsJSONRPCError(t *testing.T) {
	t.Parallel()

	const (
		wrong            = "wrong-token-0123456789"
		codeUnauthorized = ErrorCode(-32401)
	)
	w := serveWithAuth(t, testAuthToken, http.MethodPost, "/", rpcBody(MethodPing), http.Header{AuthTokenHeader: {wrong}})

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body is not JSON: %v (%s)", err, w.Body.String())
	}
	if resp.Error == nil || resp.Error.Code != codeUnauthorized || !strings.Contains(resp.Error.Message, AuthTokenHeader) {
		t.Errorf("error = %+v, want code %d and a message naming %s", resp.Error, codeUnauthorized, AuthTokenHeader)
	}
	if body := w.Body.String(); strings.Contains(body, testAuthToken) || strings.Contains(body, wrong) {
		t.Errorf("body leaks a token: %s", body)
	}
}
