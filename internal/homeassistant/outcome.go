package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
)

// ErrOutcomeUnknown marks a write that reached Home Assistant (or may have)
// but got no definite answer: a dropped WebSocket connection or a WebSocket
// request timeout/deadline after the command was sent, a REST timeout, or a
// REST 500/502/503/504. The write may or may not have been applied, so it is never
// re-sent automatically and callers must check the current state first.
var ErrOutcomeUnknown = errors.New("the request reached Home Assistant but no definite answer came back; it may or may not have been applied - check the current state before retrying")

// ErrCommandRejected marks a WebSocket command that Home Assistant answered
// with an explicit failure. The command was understood and refused, so it did
// not change anything.
var ErrCommandRejected = errors.New("command failed")

// CommandRejectedError is the ErrCommandRejected of one command, with the error
// code and message Home Assistant answered.
type CommandRejectedError struct {
	Code    string
	Message string
}

func (e *CommandRejectedError) Error() string {
	return fmt.Sprintf("%v: %s - %s", ErrCommandRejected, e.Code, e.Message)
}

// Unwrap makes errors.Is(err, ErrCommandRejected) hold.
func (e *CommandRejectedError) Unwrap() error { return ErrCommandRejected }

// readOnlyRequestKey marks a request context whose requests only read.
type readOnlyRequestKey struct{}

// withReadOnlyRequest marks the requests sent on ctx as read-only: they change
// nothing in Home Assistant even when their method is POST (template render,
// config check, an options flow walked only to read its values), so a failure
// is never tagged ErrOutcomeUnknown. The marker is set per call, since the same
// REST method can also carry a real write elsewhere.
func withReadOnlyRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, readOnlyRequestKey{}, true)
}

// isReadOnlyRequest reports whether ctx was marked by withReadOnlyRequest.
func isReadOnlyRequest(ctx context.Context) bool {
	readOnly, _ := ctx.Value(readOnlyRequestKey{}).(bool)
	return readOnly
}

// restWriteNotApplied reports whether err proves that a REST request was not
// processed by Home Assistant: a 429 (rejected before processing) or a failed
// dial (nothing was sent). Such a request is safe to re-send.
func restWriteNotApplied(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusTooManyRequests
	}

	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}

// markRESTOutcomeUnknown tags the error of a non-idempotent REST request that
// may have been applied with ErrOutcomeUnknown (the original error stays in
// the chain). Idempotent methods (GET, HEAD, empty) and errors for which
// mayHaveApplied is false are returned unchanged.
func markRESTOutcomeUnknown(method string, mayHaveApplied bool, err error) error {
	if err == nil || !mayHaveApplied {
		return err
	}
	switch method {
	case "", http.MethodGet, http.MethodHead:
		return err
	}
	return fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
}
