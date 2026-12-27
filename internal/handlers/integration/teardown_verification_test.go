//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// fakeTeardownClient answers every list call of the teardown. down decides per call whether the
// connection is dead; a dead one blocks until ctx ends, like a request on a dropped WebSocket.
type fakeTeardownClient struct {
	homeassistant.Client

	down   func() bool
	areas  []homeassistant.AreaRegistryEntry
	tagErr error

	stateCalls     int
	deleteAreaErr  error
	deleteAreaCall int
}

func (f *fakeTeardownClient) wait(ctx context.Context) error {
	if f.down != nil && f.down() {
		<-ctx.Done()
	}
	return ctx.Err()
}

func (f *fakeTeardownClient) GetStates(ctx context.Context) ([]homeassistant.Entity, error) {
	f.stateCalls++
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) ListAutomations(ctx context.Context) ([]homeassistant.Automation, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) ListScripts(ctx context.Context) ([]homeassistant.Entity, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) ListScenes(ctx context.Context) ([]homeassistant.Entity, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) GetAreaRegistry(ctx context.Context) ([]homeassistant.AreaRegistryEntry, error) {
	return f.areas, f.wait(ctx)
}

func (f *fakeTeardownClient) DeleteArea(context.Context, string) error {
	f.deleteAreaCall++
	if f.deleteAreaErr != nil {
		return f.deleteAreaErr
	}
	f.areas = nil
	return nil
}

func (f *fakeTeardownClient) ListDashboards(ctx context.Context) ([]homeassistant.DashboardEntry, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) GetLabelRegistry(ctx context.Context) ([]homeassistant.LabelRegistryEntry, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) GetFloorRegistry(ctx context.Context) ([]homeassistant.FloorRegistryEntry, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) GetTags(ctx context.Context) ([]homeassistant.TagRegistryEntry, error) {
	if f.tagErr != nil {
		return nil, f.tagErr
	}
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) GetZones(ctx context.Context) ([]homeassistant.ZoneRegistryEntry, error) {
	return nil, f.wait(ctx)
}

func (f *fakeTeardownClient) GetPersons(ctx context.Context) ([]homeassistant.PersonRegistryEntry, error) {
	return nil, f.wait(ctx)
}

func testArea() []homeassistant.AreaRegistryEntry {
	return []homeassistant.AreaRegistryEntry{{AreaID: "mcptest_1a2b3c4d_area"}, {AreaID: "kitchen"}}
}

func TestCleanupAndVerify_CleanOnFirstAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeTeardownClient{areas: testArea()}

		require.NoError(t, cleanupAndVerify(t.Context(), fake, t.Logf))

		assert.Equal(t, 1, fake.deleteAreaCall)
		assert.Equal(t, 2, fake.stateCalls, "one cleanup and one check, no retry")
	})
}

// TestCleanupAndVerify_RetriesAfterConnectionDrop pins that a drop as long as the WebSocket
// client needs to notice a dead connection does not fail the suite, and that the retry deletes too.
func TestCleanupAndVerify_RetriesAfterConnectionDrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ws := homeassistant.DefaultWSClientConfig()
		drop := ws.PingInterval + ws.PingTimeout
		start := time.Now()
		fake := &fakeTeardownClient{areas: testArea(), down: func() bool { return time.Since(start) < drop }}

		require.NoError(t, cleanupAndVerify(t.Context(), fake, t.Logf))

		assert.Equal(t, 1, fake.deleteAreaCall)
	})
}

// TestCleanupAndVerify_FailsWhenConnectionStaysDown pins both halves of the contract: an
// unverified cleanup is an error, and it is reported before teardownReserve is used up.
func TestCleanupAndVerify_FailsWhenConnectionStaysDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		fake := &fakeTeardownClient{down: func() bool { return true }}

		err := cleanupAndVerify(t.Context(), fake, t.Logf)

		require.ErrorIs(t, err, context.DeadlineExceeded)
		for _, kind := range []string{"entities", "areas", "dashboards", "labels", "floors", "tags", "zones", "persons"} {
			assert.ErrorContains(t, err, "could not verify the cleanup of test "+kind)
		}
		assert.LessOrEqual(t, time.Since(start), teardownTimeout)
	})
}

func TestCleanupAndVerify_FailsWhenOneCheckFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tagErr := errors.New("tag registry exploded")

		err := cleanupAndVerify(t.Context(), &fakeTeardownClient{tagErr: tagErr}, t.Logf)

		require.ErrorIs(t, err, tagErr)
		assert.NotContains(t, err.Error(), "areas")
	})
}

func TestCleanupAndVerify_FailsOnLeftovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &fakeTeardownClient{areas: testArea(), deleteAreaErr: errors.New("refused")}

		err := cleanupAndVerify(t.Context(), fake, t.Logf)

		require.ErrorContains(t, err, "test areas still remain after cleanup: [mcptest_1a2b3c4d_area]")
		assert.NotContains(t, err.Error(), "kitchen")
	})
}
