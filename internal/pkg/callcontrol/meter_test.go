package callcontrol_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/callcontrol"
)

func TestMeter(t *testing.T) {
	var sent atomic.Uint64
	sent.Store(1 << 40)
	m := callcontrol.NewMeter(sent.Load)
	time.Sleep(50 * time.Millisecond)
	bandwidth, cpu := m.Read()
	assert.Zero(t, bandwidth, "what was sent before does not count")
	assert.GreaterOrEqual(t, cpu, 0.0)
	assert.LessOrEqual(t, cpu, 100.0)

	start := time.Now()
	sent.Add(100_000)
	time.Sleep(100 * time.Millisecond)
	bandwidth, _ = m.Read()
	assert.Positive(t, bandwidth)
	assert.LessOrEqual(t, float64(bandwidth), 800_000/0.1, "no more than over the time slept")
	assert.GreaterOrEqual(t, float64(bandwidth), 800_000/(time.Since(start).Seconds()+0.1))
	bandwidth, _ = m.Read()
	assert.Zero(t, bandwidth)
}
