// Package homeassistant provides client factories and management for Home Assistant API.
package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

// errPoolClosed is returned by GetOrCreate once Close has been called.
var errPoolClosed = errors.New("client pool closed")

// poolConnectBound is the outer bound of a pooled client's dial. The dial is
// detached from its callers, so this bound alone stops a hung dial.
const poolConnectBound = 2 * defaultRequestTimeout

// ClientPool manages a pool of Home Assistant clients, one per token.
// It provides thread-safe access to clients and automatic cleanup of idle connections.
// No network I/O runs under mu: under mu the pool only adds and removes map
// entries. Pool dials run outside mu, one per token (singleflight); each waiter
// gives up at its own deadline, and a dial whose first caller left is still
// pooled. A removed client (unusable, evicted, idle, or the loser of a dial
// race) is closed in a background goroutine tracked by pending. Dials are
// tracked by pending too, and Close cuts them via lifeCtx.
type ClientPool struct {
	baseURL      string
	restConfig   *RESTClientConfig
	wsConfig     *WSClientConfig // nil = WebSocket client defaults
	cacheConfig  *config.CacheConfig
	clients      map[string]*pooledClient
	mu           sync.RWMutex
	closed       bool // guarded by mu; set by Close, never reset
	connectGroup singleflight.Group
	maxIdle      time.Duration
	// maxSize caps pooled entries (0 = unlimited); a client being closed in
	// the background still holds its socket for up to one close handshake.
	maxSize int
	stopCh  chan struct{}
	wg      sync.WaitGroup
	// closeOnce guards Close's shutdown so a second Close does not close
	// stopCh again.
	closeOnce sync.Once
	// pending tracks background closes and in-flight dials. Invariant:
	// pending.Add only with mu held and closed == false, so Close's
	// pending.Wait (after it sets closed) never races a new Add.
	pending sync.WaitGroup
	// lifeCtx ends when Close starts; it cancels every in-flight dial.
	lifeCtx    context.Context
	lifeCancel context.CancelFunc
	logger     *logging.Logger
}

// pooledClient wraps a Client with last-used timestamp for idle cleanup.
type pooledClient struct {
	client   Client
	lastUsed time.Time
}

// NewClientPool creates a new client pool for the given Home Assistant URL.
// maxIdle specifies how long an idle connection is kept before cleanup.
func NewClientPool(baseURL string, maxIdle time.Duration) *ClientPool {
	return NewClientPoolWithConfig(baseURL, maxIdle, nil, nil)
}

// NewClientPoolWithConfig creates a new client pool with REST configuration.
func NewClientPoolWithConfig(baseURL string, maxIdle time.Duration, restConfig *RESTClientConfig, logger *logging.Logger) *ClientPool {
	return NewClientPoolWithFullConfig(baseURL, maxIdle, 0, restConfig, nil, logger)
}

// PoolOption customizes a ClientPool at construction time.
type PoolOption func(*ClientPool)

// WithWSConfig sets the WebSocket client configuration (including retry
// settings) used for every client the pool creates. A nil cfg means the
// WebSocket client defaults. The config is not copied; do not mutate it after
// passing it.
func WithWSConfig(cfg *WSClientConfig) PoolOption {
	return func(p *ClientPool) { p.wsConfig = cfg }
}

// WSConfig returns the WebSocket client configuration the pool creates clients
// with, or nil when the WebSocket client defaults apply. It exposes the stored
// configuration and must not be mutated.
func (p *ClientPool) WSConfig() *WSClientConfig {
	return p.wsConfig
}

// RESTConfig returns the REST client configuration the pool creates clients
// with, or nil when the REST client defaults apply. It exposes the stored
// configuration and must not be mutated.
func (p *ClientPool) RESTConfig() *RESTClientConfig {
	return p.restConfig
}

// CacheConfig returns the cache configuration the pool creates clients with,
// or nil when caching is not configured. It exposes the stored configuration
// and must not be mutated.
func (p *ClientPool) CacheConfig() *config.CacheConfig {
	return p.cacheConfig
}

// NewClientPoolWithFullConfig creates a new client pool with REST, cache, and size configuration.
// maxSize limits the number of pooled clients; 0 means unlimited.
// Optional PoolOptions (e.g. WithWSConfig) are applied before the cleanup goroutine starts.
func NewClientPoolWithFullConfig(baseURL string, maxIdle time.Duration, maxSize int, restConfig *RESTClientConfig, cacheConfig *config.CacheConfig, logger *logging.Logger, opts ...PoolOption) *ClientPool {
	if logger == nil {
		logger = logging.New(logging.LevelInfo)
	}

	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	p := &ClientPool{
		baseURL:     baseURL,
		restConfig:  restConfig,
		cacheConfig: cacheConfig,
		clients:     make(map[string]*pooledClient),
		maxIdle:     maxIdle,
		maxSize:     maxSize,
		stopCh:      make(chan struct{}),
		lifeCtx:     lifeCtx,
		lifeCancel:  lifeCancel,
		logger:      logger,
	}
	for _, opt := range opts {
		opt(p)
	}

	// Start idle cleanup goroutine
	p.wg.Add(1)
	go p.cleanupLoop()

	cacheEnabled := cacheConfig != nil && cacheConfig.Enabled
	logger.Debug("Client pool created", "baseURL", baseURL, "maxIdle", maxIdle, "cacheEnabled", cacheEnabled)
	return p
}

// GetOrCreate returns an existing client for the token or creates a new one.
// The client is connected before being returned. Concurrent callers for one
// token share a single dial; each caller waits for it only until its own ctx
// ends, and the dial goes on (and is pooled) when callers leave.
func (p *ClientPool) GetOrCreate(ctx context.Context, token string) (Client, error) {
	if client, ok, err := p.pooled(token); err != nil || ok {
		return client, err
	}

	ch := p.connectGroup.DoChan(token, func() (any, error) {
		return p.connect(ctx, token)
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		client, _ := res.Val.(Client)
		return client, nil
	case <-ctx.Done():
		// The cause keeps errToolCallBudget visible to the server's budget note.
		return nil, fmt.Errorf("waiting for Home Assistant connection: %w", context.Cause(ctx))
	}
}

// pooled returns the usable pooled client for token (ok = true) and bumps its
// lastUsed. An unusable entry is removed and closed in the background
// (ok = false). It returns errPoolClosed once Close has been called.
func (p *ClientPool) pooled(token string) (client Client, ok bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return nil, false, errPoolClosed
	}
	pc, exists := p.clients[token]
	if !exists {
		return nil, false, nil
	}
	if !isClientUsable(pc.client) {
		p.logger.Debug("Removing unusable client from pool", "tokenHash", hashToken(token))
		delete(p.clients, token)
		p.closeInBackground(hashToken(token), pc.client)
		return nil, false, nil
	}
	pc.lastUsed = time.Now()
	p.logger.Trace("Returning cached client", "tokenHash", hashToken(token))
	return pc.client, true, nil
}

// connect dials a new client for token without holding mu, then inserts it.
// The dial is registered in pending (beginDial) and does not start once Close
// has been called. A client that arrives after Close is closed here, still
// inside the tracked dial, instead of pooled. Clients it displaces (an
// unusable entry, the LRU victim, or its own client when a usable entry won)
// are closed in the background.
func (p *ClientPool) connect(ctx context.Context, token string) (Client, error) {
	if !p.beginDial() {
		return nil, errPoolClosed
	}
	defer p.pending.Done()

	client, err := p.dial(ctx, token)
	if err != nil {
		return nil, err
	}
	tokenHash := hashToken(token)

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		if err := CloseClient(client); err != nil {
			p.logger.Warn("Error closing client", "tokenHash", tokenHash, "error", err)
		}
		return nil, errPoolClosed
	}
	if pc, exists := p.clients[token]; exists && isClientUsable(pc.client) {
		pc.lastUsed = time.Now()
		existing := pc.client
		p.closeInBackground(tokenHash, client)
		p.mu.Unlock()
		return existing, nil
	} else if exists {
		// Drop the unusable entry first: it must not leak, and it must not
		// count toward maxSize, since this insert replaces it.
		delete(p.clients, token)
		p.closeInBackground(tokenHash, pc.client)
	}
	if p.maxSize > 0 && len(p.clients) >= p.maxSize {
		if victim, victimHash := p.evictLRU(); victim != nil {
			p.closeInBackground(victimHash, victim)
		}
	}
	p.clients[token] = &pooledClient{client: client, lastUsed: time.Now()}
	size := len(p.clients)
	p.mu.Unlock()

	p.logger.Debug("Client added to pool", "tokenHash", tokenHash, "poolSize", size)
	return client, nil
}

// beginDial registers a dial in pending. It reports false once Close has
// been called; the dial must then not start.
func (p *ClientPool) beginDial() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	p.pending.Add(1)
	return true
}

// dial creates a connected client for token. The dial is detached from ctx's
// cancellation (bounded by poolConnectBound), so a client whose first caller
// left is still pooled, but Close cuts it via lifeCtx: a dial that fails once
// Close has started returns errPoolClosed.
func (p *ClientPool) dial(ctx context.Context, token string) (Client, error) {
	dialCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), poolConnectBound)
	defer cancel()
	stop := context.AfterFunc(p.lifeCtx, cancel)
	defer stop()

	tokenHash := hashToken(token)
	p.logger.Info("Creating new client for pool", "tokenHash", tokenHash)
	client, err := NewClientWithOptions(dialCtx, p.baseURL, token, p.clientOptions())
	if err == nil {
		return client, nil
	}
	if p.lifeCtx.Err() != nil {
		p.logger.Debug("Pool dial canceled by Close", "tokenHash", tokenHash, "error", err)
		return nil, errPoolClosed
	}
	p.logger.Error("Failed to create client", "tokenHash", tokenHash, "error", err)
	return nil, err
}

// clientOptions returns the options used to create every client in this pool.
func (p *ClientPool) clientOptions() ClientOptions {
	return ClientOptions{
		WSConfig:    p.wsConfig,
		RESTConfig:  p.restConfig,
		CacheConfig: p.cacheConfig,
		Logger:      p.logger,
	}
}

// evictLRU removes the least-recently-used client from the pool and returns
// it with its token hash (nil when the pool is empty). It closes nothing: the
// caller closes the victim outside the lock (closeInBackground).
// Must be called with p.mu write lock held.
func (p *ClientPool) evictLRU() (Client, string) {
	var oldestToken string
	var oldestTime time.Time
	for token, pc := range p.clients {
		if oldestToken == "" || pc.lastUsed.Before(oldestTime) {
			oldestToken, oldestTime = token, pc.lastUsed
		}
	}
	if oldestToken != "" {
		p.logger.Info("Evicting LRU client from pool", "tokenHash", hashToken(oldestToken), "idleFor", time.Since(oldestTime))
		victim := p.clients[oldestToken].client
		delete(p.clients, oldestToken)
		return victim, hashToken(oldestToken)
	}
	return nil, ""
}

// closeInBackground closes the client in its own goroutine, tracked by
// p.pending so Close can wait for it. A close error is logged at Warn with the
// client's token hash.
// Must be called with p.mu write lock held and !p.closed (the pending.Add
// invariant).
func (p *ClientPool) closeInBackground(tokenHash string, client Client) {
	p.pending.Add(1)
	go func() {
		defer p.pending.Done()
		if err := CloseClient(client); err != nil {
			p.logger.Warn("Error closing client", "tokenHash", tokenHash, "error", err)
		}
	}()
}

// Close cancels in-flight dials, stops the cleanup goroutine, closes all
// pooled clients in parallel, and waits for the dials and background closes
// to finish, so no pool-owned socket is open when it returns. It returns the
// joined close errors of the pooled clients (background close errors are
// only logged). The pool stays closed: later GetOrCreate calls return
// errPoolClosed, and a dial still in flight returns errPoolClosed and closes
// its client instead of pooling it. Close is idempotent; calls after the
// first return nil.
func (p *ClientPool) Close() error {
	var err error
	p.closeOnce.Do(func() {
		p.lifeCancel()
		close(p.stopCh)
		p.wg.Wait()

		p.mu.Lock()
		p.closed = true
		owned := p.clients
		p.clients = make(map[string]*pooledClient)
		p.mu.Unlock()

		p.logger.Info("Closing client pool", "clientCount", len(owned))
		err = p.closeAll(owned)
		// closed is set, so no new pending.Add can race this Wait.
		p.pending.Wait()

		p.logger.Debug("Client pool closed")
	})
	return err
}

// closeAll closes the given clients in parallel and returns their close
// errors joined.
func (p *ClientPool) closeAll(owned map[string]*pooledClient) error {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for token, pc := range owned {
		wg.Go(func() {
			tokenHash := hashToken(token)
			p.logger.Debug("Closing pooled client", "tokenHash", tokenHash)
			if err := CloseClient(pc.client); err != nil {
				p.logger.Warn("Error closing client", "tokenHash", tokenHash, "error", err)
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// cleanupLoop periodically removes idle clients from the pool.
func (p *ClientPool) cleanupLoop() {
	defer p.wg.Done()

	ticker := time.NewTicker(p.maxIdle / 2)
	defer ticker.Stop()

	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			p.cleanupIdleClients()
		}
	}
}

// cleanupIdleClients removes clients that haven't been used within maxIdle
// duration and closes them in the background.
func (p *ClientPool) cleanupIdleClients() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return
	}
	now := time.Now()
	removedCount := 0
	for token, pc := range p.clients {
		if now.Sub(pc.lastUsed) > p.maxIdle {
			p.logger.Debug("Removing idle client", "tokenHash", hashToken(token), "idleFor", now.Sub(pc.lastUsed))
			delete(p.clients, token)
			p.closeInBackground(hashToken(token), pc.client)
			removedCount++
		}
	}
	if removedCount > 0 {
		p.logger.Info("Idle cleanup completed", "removed", removedCount, "remaining", len(p.clients))
	}
}

// Size returns the current number of clients in the pool.
func (p *ClientPool) Size() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.clients)
}

// isClientConnected checks if the client still has an active connection.
// Uses type assertion to check for IsConnected method (implemented by WSClient).
func isClientConnected(client Client) bool {
	if checker, ok := client.(interface{ IsConnected() bool }); ok {
		return checker.IsConnected()
	}
	// If no connection check available, assume connected (optimistic)
	return true
}

// isClientUsable reports whether the pooled client is worth keeping: it is
// connected or still reconnecting. Prefers IsUsable (WSClient and its
// wrappers), falls back to IsConnected, and is optimistic when neither exists.
func isClientUsable(client Client) bool {
	if checker, ok := client.(interface{ IsUsable() bool }); ok {
		return checker.IsUsable()
	}
	return isClientConnected(client)
}

// hashToken creates a short hash of the token for safe logging.
// Never logs the actual token to prevent security issues.
func hashToken(token string) string {
	if len(token) < 8 {
		return "***"
	}
	// Use first 4 and last 4 characters as identifier
	return token[:4] + "..." + token[len(token)-4:]
}
