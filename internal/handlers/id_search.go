package handlers

import (
	"context"
	"errors"
)

// searchAborted decides whether a failed candidate fetch ends an ID lookup. It returns
// ctx.Err() when ctx is done and err when err is a context cancellation or deadline error;
// nil means the candidate is simply skipped. Without it a spent budget reads as "not found".
func searchAborted(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
