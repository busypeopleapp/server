// Package backoff gives the pauses between two attempts to reach a server.
package backoff

import (
	"context"
	"math/rand/v2"
	"time"
)

const (
	// first is the first pause, and longest the longest, give or take
	// jitter.
	first   = 500 * time.Millisecond
	longest = 30 * time.Second
	jitter  = 0.2

	// maxDoublings keeps the shift from overflowing: longest comes sooner.
	maxDoublings = 10
)

// ctxKey is the context key of the pauses of [With].
type ctxKey struct{}

// Delay is the pause after a number of failures in a row, before the next
// attempt: doubling, give or take 20%. It starts from 0.
func Delay(failures int) time.Duration {
	d := min(first<<min(failures, maxDoublings), longest)
	return time.Duration(float64(d) * (1 - jitter + 2*jitter*rand.Float64())) //nolint:gosec // G404: no secret
}

// With makes [From] answer other pauses: the tests do not wait for the real
// ones.
func With(ctx context.Context, delay func(failures int) time.Duration) context.Context {
	return context.WithValue(ctx, ctxKey{}, delay)
}

// From gives the pauses of a context: [Delay] without [With].
func From(ctx context.Context) func(failures int) time.Duration {
	if delay, ok := ctx.Value(ctxKey{}).(func(int) time.Duration); ok {
		return delay
	}
	return Delay
}
