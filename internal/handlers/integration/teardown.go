//go:build integration

package integration

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const (
	// teardownTimeout bounds cleanupAndVerify. The WebSocket client can need PingInterval +
	// PingTimeout (40 s) to notice a dead connection before it reconnects, so one CleanupTimeout
	// is not enough to outlast a short drop.
	teardownTimeout = 3 * CleanupTimeout

	// teardownAttempts is how often cleanup and verification are tried within teardownTimeout.
	teardownAttempts = 3

	// teardownRetryDelay is the pause between two attempts.
	teardownRetryDelay = 2 * time.Second
)

// leftoverChecks lists what the teardown verifies, one entry per kind of test object.
var leftoverChecks = []struct {
	kind  string
	count func(context.Context, homeassistant.Client) (int, []string, error)
}{
	{"entities", CountTestEntities},
	{"areas", CountTestAreas},
	{"dashboards", CountTestDashboards},
	{"labels", CountTestLabels},
	{"floors", CountTestFloors},
	{"tags", CountTestTags},
	{"zones", CountTestZones},
	{"persons", CountTestPersons},
}

// cleanupAndVerify removes all test objects and checks that none remain. It retries when objects
// remain or a check failed, so that a short connection drop does not fail a run. The error of the
// last attempt means that test objects remain or that nobody knows whether they do.
func cleanupAndVerify(ctx context.Context, client homeassistant.Client, logf func(format string, args ...any)) error {
	ctx, cancel := context.WithTimeout(ctx, teardownTimeout)
	defer cancel()

	var err error
	for attempt := 1; attempt <= teardownAttempts; attempt++ {
		if err = cleanupAndVerifyOnce(ctx, client, logf); err == nil {
			return nil
		}
		if attempt == teardownAttempts {
			break
		}

		logf("Post-test cleanup attempt %d of %d failed: %v", attempt, teardownAttempts, err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(teardownRetryDelay):
		}
	}
	return err
}

// cleanupAndVerifyOnce is one attempt of cleanupAndVerify, with its own CleanupTimeout. A cleanup
// error alone is only logged: the leftover checks decide whether it mattered.
func cleanupAndVerifyOnce(ctx context.Context, client homeassistant.Client, logf func(format string, args ...any)) error {
	ctx, cancel := context.WithTimeout(ctx, CleanupTimeout)
	defer cancel()

	if err := CleanupAllTestEntities(ctx, client); err != nil {
		logf("Post-test cleanup warning: %v", err)
	}

	var errs []error
	for _, check := range leftoverChecks {
		count, leftovers, err := check.count(ctx, client)
		if err != nil {
			errs = append(errs, fmt.Errorf("could not verify the cleanup of test %s: %w", check.kind, err))
		} else if count > 0 {
			errs = append(errs, fmt.Errorf("test %s still remain after cleanup: %v", check.kind, leftovers))
		}
	}
	return stderrors.Join(errs...)
}
