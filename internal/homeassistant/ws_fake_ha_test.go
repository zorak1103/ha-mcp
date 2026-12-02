package homeassistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeHA is a minimal Home Assistant websocket server for concurrency tests.
// It performs the auth handshake and answers every command with a success
// result, enforcing HA's rule that message ids must strictly increase per
// connection (a repeated or lower id gets an "id_reuse" error, like real HA).
type fakeHA struct {
	// URL is the http:// base URL of the server.
	URL string
	// conns counts authenticated connections so far; each connection gets the
	// 1-based number it was counted with.
	conns atomic.Int32
	// received counts non-auth commands received across all connections.
	received atomic.Int32

	// authAttempts counts connections whose client sent an "auth" message,
	// whether or not the server then accepted it.
	authAttempts atomic.Int32

	attempts        atomic.Int32
	authInvalidOn   int32
	holdOnConn      int32
	holdTypes       map[string]struct{}
	pauseReads      <-chan struct{}
	dropAfterAuthOn int32
	acceptLimit     int32
	authDelays      map[string]time.Duration
	authHangs       map[string]struct{}

	mu             sync.Mutex
	active         map[*websocket.Conn]struct{}
	receivedByType map[string]int
	stop           chan struct{}
}

// fakeHAOption configures a fakeHA.
type fakeHAOption func(*fakeHA)

// withHoldOnConn makes commands of any listed type on connection n get no reply.
//
//nolint:unparam // n picks the connection; every current test holds on connection 1.
func withHoldOnConn(n int32, msgTypes ...string) fakeHAOption {
	return func(f *fakeHA) {
		f.holdOnConn = n
		f.holdTypes = make(map[string]struct{}, len(msgTypes))
		for _, t := range msgTypes {
			f.holdTypes[t] = struct{}{}
		}
	}
}

// receivedCount returns how many commands of msgType the server has received
// across all connections.
func (f *fakeHA) receivedCount(msgType string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.receivedByType[msgType]
}

// withPauseReads makes the server wait on ch after auth before reading commands.
func withPauseReads(ch <-chan struct{}) fakeHAOption {
	return func(f *fakeHA) { f.pauseReads = ch }
}

// withDropAfterAuthOnConn makes connection n close right after auth_ok.
func withDropAfterAuthOnConn(n int32) fakeHAOption {
	return func(f *fakeHA) { f.dropAfterAuthOn = n }
}

// withAuthInvalidOnAttempt answers exactly the n-th auth attempt (1-based,
// counted in authAttempts: connections that reached the "auth" message) with
// HA's auth_invalid and closes it. A rejected attempt is not counted in
// conns, which keeps meaning "authenticated connections".
//
//nolint:unparam // n picks the attempt; every current test rejects the first reconnect (attempt 2).
func withAuthInvalidOnAttempt(n int32) fakeHAOption {
	return func(f *fakeHA) { f.authInvalidOn = n }
}

// withAuthDelay makes the server wait d before answering an auth message that
// carries token (other tokens are answered at once). The wait ends early when
// the connection or the server goes away.
func withAuthDelay(token string, d time.Duration) fakeHAOption {
	return func(f *fakeHA) {
		if f.authDelays == nil {
			f.authDelays = make(map[string]time.Duration)
		}
		f.authDelays[token] = d
	}
}

// withAuthHang makes the server never answer an auth message that carries
// token: after counting the attempt it only reads until the connection fails,
// so the connection ends (and leaves activeConns) as soon as the client hangs
// up. r.Context() of a hijacked connection does not end on hang-up, which is
// why it reads instead of waiting on ctx.
func withAuthHang(token string) fakeHAOption {
	return func(f *fakeHA) {
		if f.authHangs == nil {
			f.authHangs = make(map[string]struct{})
		}
		f.authHangs[token] = struct{}{}
	}
}

// activeConns returns how many server connections are still open.
func (f *fakeHA) activeConns() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.active)
}

// withAcceptLimit rejects connection attempts beyond n with HTTP 503.
func withAcceptLimit(n int32) fakeHAOption {
	return func(f *fakeHA) { f.acceptLimit = n }
}

// newFakeHA starts a fake HA server that is shut down at test cleanup.
func newFakeHA(t *testing.T, opts ...fakeHAOption) *fakeHA {
	t.Helper()
	f := &fakeHA{
		active:         make(map[*websocket.Conn]struct{}),
		receivedByType: make(map[string]int),
		stop:           make(chan struct{}),
	}
	for _, opt := range opts {
		opt(f)
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	f.URL = srv.URL
	t.Cleanup(func() {
		close(f.stop)
		f.dropAll()
		srv.Close()
	})
	return f
}

// dropAll closes every active server connection with StatusGoingAway.
func (f *fakeHA) dropAll() {
	f.mu.Lock()
	conns := make([]*websocket.Conn, 0, len(f.active))
	for c := range f.active {
		conns = append(conns, c)
	}
	f.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.Close(websocket.StatusGoingAway, "fake HA drop")
		}()
	}
	wg.Wait()
}

func (f *fakeHA) track(c *websocket.Conn) {
	f.mu.Lock()
	f.active[c] = struct{}{}
	f.mu.Unlock()
}

func (f *fakeHA) untrack(c *websocket.Conn) {
	f.mu.Lock()
	delete(f.active, c)
	f.mu.Unlock()
}

func (f *fakeHA) handle(w http.ResponseWriter, r *http.Request) {
	attempt := f.attempts.Add(1)
	if f.acceptLimit > 0 && attempt > f.acceptLimit {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(-1)
	// Track before the handshake: the client's Connect returns as soon as it
	// reads auth_ok, and a dropAll right after must already see this conn.
	f.track(conn)
	defer f.untrack(conn)

	ctx := r.Context()
	num, ok := f.handshake(ctx, conn)
	if !ok {
		return
	}
	if num == f.dropAfterAuthOn {
		_ = conn.Close(websocket.StatusGoingAway, "fake HA drop after auth")
		return
	}

	if f.pauseReads != nil {
		select {
		case <-f.pauseReads:
		case <-f.stop:
			return
		case <-ctx.Done():
			return
		}
	}
	f.serve(ctx, conn, num)
}

// handshake runs auth_required -> auth -> auth_ok (or auth_invalid for the
// configured attempt, which reports false). On success it returns the
// connection's 1-based number, counted in conns before auth_ok is written so
// the count is visible by the time the client's Connect returns.
func (f *fakeHA) handshake(ctx context.Context, conn *websocket.Conn) (int32, bool) {
	if conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_required","ha_version":"2026.1.0"}`)) != nil {
		return 0, false
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		return 0, false
	}
	var msg struct {
		Type        string `json:"type"`
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(data, &msg) != nil || msg.Type != "auth" {
		return 0, false
	}
	attempt := f.authAttempts.Add(1)
	if _, hang := f.authHangs[msg.AccessToken]; hang {
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return 0, false
			}
		}
	}
	if !f.waitAuthDelay(ctx, msg.AccessToken) {
		return 0, false
	}
	if attempt == f.authInvalidOn {
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_invalid","message":"Invalid access token or password"}`))
		_ = conn.Close(websocket.StatusPolicyViolation, "auth invalid")
		return 0, false
	}
	num := f.conns.Add(1)
	if conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_ok","ha_version":"2026.1.0"}`)) != nil {
		return 0, false
	}
	return num, true
}

// waitAuthDelay sleeps the auth delay configured for token. It reports false
// when the connection or the server went away first.
func (f *fakeHA) waitAuthDelay(ctx context.Context, token string) bool {
	delay, ok := f.authDelays[token]
	if !ok {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-f.stop:
		return false
	case <-ctx.Done():
		return false
	}
}

// serve is the per-connection reader: it tracks the last id seen and replies.
func (f *fakeHA) serve(ctx context.Context, conn *websocket.Conn, num int32) {
	var lastID int64
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var cmd struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}
		if json.Unmarshal(data, &cmd) != nil {
			continue
		}
		f.received.Add(1)
		f.mu.Lock()
		f.receivedByType[cmd.Type]++
		f.mu.Unlock()

		var reply string
		if cmd.ID <= lastID {
			reply = fmt.Sprintf(`{"id":%d,"type":"result","success":false,"error":{"code":"id_reuse","message":"Identifier values have to increase."}}`, cmd.ID)
		} else {
			lastID = cmd.ID
			if _, held := f.holdTypes[cmd.Type]; held && num == f.holdOnConn {
				continue
			}
			reply = fmt.Sprintf(`{"id":%d,"type":"result","success":true,"result":{}}`, cmd.ID)
		}
		if conn.Write(ctx, websocket.MessageText, []byte(reply)) != nil {
			return
		}
	}
}
