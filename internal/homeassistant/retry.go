// Package homeassistant provides retry logic for transient failures.
package homeassistant

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/logging"
)

// RetryConfig holds configuration for request retry behavior.
type RetryConfig struct {
	// MaxRetries is the maximum number of retry attempts (0 = no retries).
	MaxRetries int
	// InitialDelay is the starting delay between retry attempts.
	InitialDelay time.Duration
	// MaxDelay is the maximum delay cap between retry attempts.
	MaxDelay time.Duration
	// BackoffFactor is the multiplier applied to the delay after each attempt.
	BackoffFactor float64
}

// DefaultRetryConfig returns the default retry configuration.
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries:    3,
		InitialDelay:  100 * time.Millisecond,
		MaxDelay:      5 * time.Second,
		BackoffFactor: 2.0,
	}
}

// RetryManager manages retry logic with exponential backoff.
type RetryManager struct {
	config RetryConfig
	logger *logging.Logger
}

// NewRetryManager creates a new RetryManager with the given configuration.
func NewRetryManager(config RetryConfig, logger *logging.Logger) *RetryManager {
	if logger == nil {
		logger = logging.New(logging.LevelInfo)
	}
	return &RetryManager{
		config: config,
		logger: logger,
	}
}

// Retry executes the operation with retry logic for transient failures.
// It will retry up to MaxRetries times for retryable errors, using exponential backoff.
// Non-retryable errors are returned immediately without retry.
func (r *RetryManager) Retry(ctx context.Context, operation func() error) error {
	return r.RetryIf(ctx, operation, IsRetryableError)
}

// RetryIf is Retry with a caller-supplied retry predicate: an error is retried
// only when retryable(err) returns true. retryable must be non-nil.
func (r *RetryManager) RetryIf(ctx context.Context, operation func() error, retryable func(error) bool) error {
	if r.config.MaxRetries <= 0 {
		// No retries configured, execute once
		return operation()
	}

	var lastErr error
	for attempt := 0; attempt <= r.config.MaxRetries; attempt++ {
		// Check context before each attempt
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Execute the operation
		err := operation()
		if err == nil {
			// Success
			if attempt > 0 {
				r.logger.Debug("Operation succeeded after retry", "attempt", attempt+1)
			}
			return nil
		}

		lastErr = err

		// Check if error is retryable
		if !retryable(err) {
			r.logger.Debug("Non-retryable error, stopping retries", "error", err)
			return err
		}

		// Check if we have retries left
		if attempt >= r.config.MaxRetries {
			r.logger.Debug("Max retries exceeded", "attempts", attempt+1, "error", err)
			break
		}

		// Calculate backoff delay
		delay := r.CalculateBackoff(attempt)
		r.logger.Debug("Retrying operation",
			"attempt", attempt+1,
			"maxRetries", r.config.MaxRetries,
			"delay", delay,
			"error", err,
		)

		// Wait for backoff duration
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			// Continue to next attempt
		}
	}

	return lastErr
}

// CalculateBackoff computes the delay for a given attempt number (0-indexed).
func (r *RetryManager) CalculateBackoff(attempt int) time.Duration {
	if attempt <= 0 {
		return r.config.InitialDelay
	}

	delay := float64(r.config.InitialDelay) * math.Pow(r.config.BackoffFactor, float64(attempt))
	if delay > float64(r.config.MaxDelay) {
		return r.config.MaxDelay
	}
	return time.Duration(delay)
}

// notSentError marks a failure that happened before the command reached the
// wire (not connected, write timeout, ...). Nothing was delivered to Home
// Assistant, so retrying cannot duplicate a side effect.
type notSentError struct{ err error }

// Error returns the wrapped error's message unchanged.
func (e *notSentError) Error() string { return e.err.Error() }

// Unwrap returns the wrapped error.
func (e *notSentError) Unwrap() error { return e.err }

// newNotSentError wraps err as a pre-send failure that is safe to retry.
func newNotSentError(err error) error { return &notSentError{err: err} }

// sentError marks a failure after the command reached the wire (response
// timeout, ctx deadline, lost connection): Home Assistant may have applied it,
// so a state-changing command must not be re-sent.
type sentError struct{ err error }

// Error returns the wrapped error's message unchanged.
func (e *sentError) Error() string { return e.err.Error() }

// Unwrap returns the wrapped error.
func (e *sentError) Unwrap() error { return e.err }

// newSentError wraps err as a post-send failure whose outcome is unknown.
func newSentError(err error) error { return &sentError{err: err} }

// IsRetryableError determines if an error is transient and should be retried.
func IsRetryableError(err error) bool {
	if err == nil {
		return false
	}

	// Pre-send failures are always retryable. This must precede the context
	// check: a write timeout wraps context.DeadlineExceeded but is not the
	// caller's cancellation (RetryManager.Retry checks ctx.Err() itself).
	var notSent *notSentError
	if errors.As(err, &notSent) {
		return true
	}

	// Context errors are not retryable
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	// Check for APIError with retryable status code
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return IsRetryableHTTPStatus(apiErr.StatusCode)
	}

	// A timeout is retryable. Any other net.Error (e.g. a *url.Error or
	// *net.OpError wrapping "connection refused") falls through to the message
	// list below instead of being rejected outright.
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	// Check for specific error messages that indicate transient failures
	errMsg := err.Error()
	retryableMessages := []string{
		"connection reset",
		"connection refused",
		"connection closed",
		"broken pipe",
		"EOF",
		"no such host",
		"dial tcp",
		"i/o timeout",
		"TLS handshake",
	}

	for _, msg := range retryableMessages {
		if strings.Contains(strings.ToLower(errMsg), strings.ToLower(msg)) {
			return true
		}
	}

	return false
}

// IsRetryableHTTPStatus determines if an HTTP status code indicates a retryable error.
func IsRetryableHTTPStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusTooManyRequests: // 429 - Rate limited
		return true
	case http.StatusInternalServerError: // 500
		return true
	case http.StatusBadGateway: // 502
		return true
	case http.StatusServiceUnavailable: // 503
		return true
	case http.StatusGatewayTimeout: // 504
		return true
	default:
		return false
	}
}

// isRetryableRESTError decides whether a failed REST request may be re-sent.
// Idempotent requests (GET, HEAD, or an empty method) retry on any transient
// failure. Every other method retries only in two cases: a 429, which means
// the request was rejected before processing, or a failed dial (nothing was
// sent).
func isRetryableRESTError(method string, err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	switch method {
	case "", http.MethodGet, http.MethodHead:
		return IsRetryableError(err)
	}

	return restWriteNotApplied(err)
}
