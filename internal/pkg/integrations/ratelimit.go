package integrations

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"busypeople.tech/server/pkg/types"
)

// Rate is the count of a call against its integration's calls per minute.
type Rate struct {
	// Allowed is false past the limit: the call is refused.
	Allowed bool
	Limit   int64
	// Remaining is how many calls are left in the window.
	Remaining int64
	// Reset is when the window ends, and the calls are counted again.
	Reset time.Time
	// FirstRefused is true for the first call refused in the window: the
	// call history records that one only.
	FirstRefused bool
}

// CountCall counts a call of an integration against its calls per minute
// (the workspace setting [WorkspaceCallsPerMinute], capped by the plan),
// in windows of a minute shared by every server through the cache store.
// The limit is read once a minute. Without the cache store, calls are not
// counted, and always allowed.
func (i *Instance) CountCall(ctx context.Context, a Access) (Rate, error) {
	limit, err := i.callsPerMinute(ctx, a.Workspace)
	if err != nil {
		return Rate{}, err
	}
	now := time.Now()
	window := now.Truncate(rateWindow)
	rate := Rate{Limit: limit, Reset: window.Add(rateWindow)}

	// Counted even if the client cancels meanwhile.
	countCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rateCountTimeout)
	defer cancel()
	n := i.cache.Incr(countCtx, rateKey(a.Integration, window), 2*rateWindow)
	if n == 0 {
		// No cache store (or it failed): not counted.
		rate.Allowed, rate.Remaining = true, limit
		return rate, nil
	}
	rate.Allowed = n <= limit
	rate.Remaining = max(limit-n, 0)
	rate.FirstRefused = n == limit+1
	return rate, nil
}

const (
	// rateWindow is the window the calls of an integration are counted in.
	rateWindow = time.Minute
	// limitCacheTTL is how long the calls per minute of a workspace are
	// kept in memory: a new value applies after this at most.
	limitCacheTTL = time.Minute
	// rateCountTimeout bounds the count of a call, so a slow cache store
	// can't hold the request.
	rateCountTimeout = time.Second
)

// cachedLimit is the calls per minute of a workspace, kept in memory.
type cachedLimit struct {
	value int64
	until time.Time
}

// callsPerMinute is the calls per minute of the integrations of a
// workspace, kept in memory for [limitCacheTTL].
func (i *Instance) callsPerMinute(ctx context.Context, workspace types.IDV7) (int64, error) {
	now := time.Now()
	i.limitsMu.Lock()
	c, ok := i.limits[workspace]
	i.limitsMu.Unlock()
	if ok && now.Before(c.until) {
		return c.value, nil
	}
	n, err := i.wsSettings.Int(ctx, workspace, WorkspaceCallsPerMinute)
	if err != nil {
		return 0, fmt.Errorf("failed to read the integrations' calls per minute: %w", err)
	}
	i.limitsMu.Lock()
	i.limits[workspace] = cachedLimit{value: n, until: now.Add(limitCacheTTL)}
	i.limitsMu.Unlock()
	return n, nil
}

// rateKey is the cache key counting the calls of an integration in a
// window.
func rateKey(integration types.IDV7, window time.Time) string {
	return "integration_calls:" + integration.String() + ":" + strconv.FormatInt(window.Unix(), 10)
}
