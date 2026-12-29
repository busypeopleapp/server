package backoff_test

import (
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration/call/internal/backoff"
)

func TestDelay(t *testing.T) {
	t.Parallel()
	for failures, middle := range map[int]time.Duration{
		0: 500 * time.Millisecond, 1: time.Second, 2: 2 * time.Second, 5: 16 * time.Second,
		6: 30 * time.Second, 100: 30 * time.Second,
	} {
		seen := map[time.Duration]bool{}
		for range 50 {
			d := backoff.Delay(failures)
			if d < middle*8/10 || d > middle*12/10 {
				t.Errorf("%s after %d failures", d, failures)
			}
			seen[d] = true
		}
		if len(seen) == 1 {
			t.Errorf("no jitter after %d failures", failures)
		}
	}
}

func TestFrom(t *testing.T) {
	t.Parallel()
	if d := backoff.From(t.Context())(0); d < 400*time.Millisecond {
		t.Errorf("%s by default", d)
	}
	ctx := backoff.With(t.Context(), func(failures int) time.Duration { return time.Duration(failures) })
	if d := backoff.From(ctx)(7); d != 7 {
		t.Errorf("%s instead of the context's", d)
	}
}
