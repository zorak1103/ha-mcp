package homeassistant

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// newOutcomeTestClient returns a REST client with a 50 ms timeout and one
// retry with short delays, so slow-server cases resolve quickly.
func newOutcomeTestClient(baseURL string) *RESTClient {
	return NewRESTClientWithConfig(baseURL, "token", RESTClientConfig{
		Timeout: 50 * time.Millisecond,
		RetryConfig: RetryConfig{
			MaxRetries:    1,
			InitialDelay:  time.Millisecond,
			MaxDelay:      5 * time.Millisecond,
			BackoffFactor: 2,
		},
	})
}

// slowHandler answers only after 200 ms (or when the client gives up).
func slowHandler(w http.ResponseWriter, r *http.Request) {
	select {
	case <-time.After(200 * time.Millisecond):
		w.WriteHeader(http.StatusOK)
	case <-r.Context().Done():
	}
}

// blockingDial returns a DialContext that waits delay (or until the dial
// context ends) before it dials, so a request context can end while the
// request is still waiting for its connection.
func blockingDial(delay time.Duration) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
}

func statusHandler(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte("body"))
	}
}

func TestRESTClient_WriteOutcome(t *testing.T) {
	t.Parallel()

	cfg := AutomationConfig{ID: "a1", Alias: "a"}

	tests := []struct {
		name     string
		handler  http.HandlerFunc
		closed   bool          // use a closed port instead of the server
		dial     time.Duration // delay every dial by this long
		ctx      func() (context.Context, context.CancelFunc)
		call     func(ctx context.Context, c *RESTClient) error
		wantErr  bool
		wantType bool // errors.Is(err, ErrOutcomeUnknown)
	}{
		{
			name:    "POST server sleeps past the client timeout",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: true,
		},
		{
			name:    "POST context deadline before the answer",
			handler: slowHandler,
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 30*time.Millisecond)
			},
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: true,
		},
		{
			name:    "POST server answers 500",
			handler: statusHandler(http.StatusInternalServerError),
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: true,
		},
		{
			name:    "POST server answers 400 is a config error",
			handler: statusHandler(http.StatusBadRequest),
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST server always answers 429",
			handler: statusHandler(http.StatusTooManyRequests),
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: false,
		},
		{
			name:   "POST dial refused",
			closed: true,
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST context canceled before the call",
			handler: statusHandler(http.StatusOK),
			ctx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, cancel
			},
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST context deadline while the dial blocks",
			handler: statusHandler(http.StatusOK),
			dial:    200 * time.Millisecond,
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 30*time.Millisecond)
			},
			call: func(ctx context.Context, c *RESTClient) error {
				return c.UpdateAutomation(ctx, "a1", cfg)
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST template render is read-only",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				_, err := c.RenderTemplate(ctx, "{{ 1 }}")
				return err
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST check_config is read-only",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				_, err := c.CheckConfig(ctx)
				return err
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST options flow init marked read-only",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				_, err := c.InitConfigEntryOptionsFlow(withReadOnlyRequest(ctx), "e1")
				return err
			},
			wantErr: true, wantType: false,
		},
		{
			name:    "POST options flow init without the marker",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				_, err := c.InitConfigEntryOptionsFlow(ctx, "e1")
				return err
			},
			wantErr: true, wantType: true,
		},
		{
			name:    "DELETE server sleeps past the client timeout",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				return c.DeleteAutomation(ctx, "a1")
			},
			wantErr: true, wantType: true,
		},
		{
			name:    "GET server sleeps past the client timeout",
			handler: slowHandler,
			call: func(ctx context.Context, c *RESTClient) error {
				_, err := c.ConfigFileEntryExists(ctx, "automation", "a1")
				return err
			},
			wantErr: true, wantType: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(tt.handler)
			baseURL := srv.URL
			if tt.closed {
				srv.Close()
			} else {
				defer srv.Close()
			}

			ctx, cancel := context.Background(), context.CancelFunc(func() {})
			if tt.ctx != nil {
				ctx, cancel = tt.ctx()
			}
			defer cancel()

			client := newOutcomeTestClient(baseURL)
			if tt.dial > 0 {
				client.httpClient.Transport.(*http.Transport).DialContext = blockingDial(tt.dial)
			}
			err := tt.call(ctx, client)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if got := errors.Is(err, ErrOutcomeUnknown); got != tt.wantType {
				t.Errorf("errors.Is(err, ErrOutcomeUnknown) = %v, want %v (err = %v)", got, tt.wantType, err)
			}
		})
	}
}

// TestRESTClient_WriteOutcome_CanceledWithoutRetries pins the pre-send context
// check: with retries off, a context that ended before the attempt means
// nothing was sent, so the write is not "outcome unknown".
func TestRESTClient_WriteOutcome_CanceledWithoutRetries(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewRESTClientWithConfig(srv.URL, "token", RESTClientConfig{
		Timeout:     50 * time.Millisecond,
		RetryConfig: RetryConfig{MaxRetries: 0},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := client.UpdateAutomation(ctx, "a1", AutomationConfig{ID: "a1"})
	if err == nil {
		t.Fatal("UpdateAutomation() error = nil, want the context error")
	}
	if errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("error = %v, must not be ErrOutcomeUnknown (nothing was sent)", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}
}

// A 429 that is followed by a timeout on the retry must still be classified
// from the last attempt: the retry may have been applied.
func TestRESTClient_WriteOutcome_RetryAfter429ThenTimeout(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		slowHandler(w, r)
	}))
	defer srv.Close()

	err := newOutcomeTestClient(srv.URL).UpdateAutomation(context.Background(), "a1", AutomationConfig{ID: "a1"})
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("error = %v, want ErrOutcomeUnknown (429 then timeout)", err)
	}
}

func TestMarkRESTOutcomeUnknown(t *testing.T) {
	t.Parallel()

	base := errors.New("boom")
	tests := []struct {
		name   string
		method string
		may    bool
		err    error
		want   bool
	}{
		{"nil error", http.MethodPost, true, nil, false},
		{"POST may have applied", http.MethodPost, true, base, true},
		{"DELETE may have applied", http.MethodDelete, true, base, true},
		{"POST not applied", http.MethodPost, false, base, false},
		{"GET", http.MethodGet, true, base, false},
		{"HEAD", http.MethodHead, true, base, false},
		{"empty method", "", true, base, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := markRESTOutcomeUnknown(tt.method, tt.may, tt.err)
			if errors.Is(got, ErrOutcomeUnknown) != tt.want {
				t.Errorf("errors.Is(ErrOutcomeUnknown) = %v, want %v", !tt.want, tt.want)
			}
			if tt.err != nil && !errors.Is(got, tt.err) {
				t.Errorf("original error lost from chain: %v", got)
			}
			if !tt.want && tt.err != nil && got.Error() != tt.err.Error() {
				t.Errorf("error changed to %v, want unchanged", got)
			}
		})
	}
}

func TestRestWriteNotApplied(t *testing.T) {
	t.Parallel()

	if !restWriteNotApplied(&APIError{StatusCode: http.StatusTooManyRequests}) {
		t.Error("429 should be not-applied")
	}
	if restWriteNotApplied(&APIError{StatusCode: http.StatusInternalServerError}) {
		t.Error("500 must not be not-applied")
	}
	if restWriteNotApplied(errors.New("x")) || restWriteNotApplied(nil) {
		t.Error("plain error / nil must not be not-applied")
	}
	if !strings.Contains(ErrOutcomeUnknown.Error(), "may or may not have been applied") {
		t.Error("ErrOutcomeUnknown text lost its guidance")
	}
}
