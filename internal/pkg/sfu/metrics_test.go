package sfu_test

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// TestSFU_Metrics is not parallel: metrics are global, and the other tests
// of the package wait for it to end before they run.
func TestSFU_Metrics(t *testing.T) {
	ts := getInstance(t)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()

	joins := testhelpers.WatchMetric(t, "bp_sfu_rooms_joins_total")
	rooms := testhelpers.WatchMetric(t, "bp_sfu_rooms_active")
	people := testhelpers.WatchMetric(t, "bp_sfu_rooms_participants")
	tracks := testhelpers.WatchMetric(t, "bp_sfu_media_tracks", "kind", sfu.SourceAudio)
	in := testhelpers.MetricValue(t, "bp_sfu_media_bytes_total", map[string]string{"direction": "in", "kind": "audio"})
	out := testhelpers.MetricValue(
		t,
		"bp_sfu_media_bytes_total",
		map[string]string{"direction": "out", "kind": "audio"},
	)
	callEnded := testhelpers.WatchMetric(t, "bp_sfu_rooms_leaves_total", "reason", "call_ended")
	left := testhelpers.WatchMetric(t, "bp_sfu_rooms_leaves_total", "reason", "left")

	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, bob, "laptop", "video", time.Now().Add(time.Hour)))
	joins(2)
	rooms(1)
	people(2)

	a.subscribe()
	b.subscribe()
	require.Equal(t, sfu.FramePublishAnswer, a.publish(webrtc.RTPCodecTypeAudio).Type)
	b.publish(webrtc.RTPCodecTypeAudio)
	for _, c := range []*client{a, b} {
		select {
		case <-c.tracks:
		case <-time.After(waitFor):
			require.FailNow(t, "no track received")
		}
	}
	tracks(2)
	assert.Eventually(t, func() bool {
		return testhelpers.MetricValue(t, "bp_sfu_media_bytes_total",
			map[string]string{"direction": "in", "kind": "audio"}) > in &&
			testhelpers.MetricValue(t, "bp_sfu_media_bytes_total",
				map[string]string{"direction": "out", "kind": "audio"}) > out
	}, waitFor, 50*time.Millisecond)

	leftBefore := testhelpers.MetricValue(t, "bp_sfu_rooms_leaves_total", map[string]string{"reason": "left"})
	a.send(map[string]any{"type": sfu.FrameLeave})
	assert.Eventually(t, func() bool {
		return testhelpers.MetricValue(t, "bp_sfu_rooms_leaves_total", map[string]string{"reason": "left"}) > leftBefore
	}, waitFor, 10*time.Millisecond)

	ts.endCall(t, "admin")
	assert.Eventually(t, func() bool { return len(ts.instance.Rooms()) == 0 }, waitFor, 10*time.Millisecond)
	left(1)
	callEnded(1)
	rooms(0)
	people(0)
	tracks(0)
}
