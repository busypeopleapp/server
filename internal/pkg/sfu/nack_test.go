package sfu_test

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
)

// maxNacksPerPacket is how many times the SFU asks for a lost packet.
const maxNacksPerPacket = 4

func TestSFU_NacksOfPausedLayerStop(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "laptop", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", time.Now().Add(time.Hour)))
	b.subscribe()
	b.send(map[string]any{"type": sfu.FrameLayer, "id": 2, "user": alice, "device": "laptop", "quality": "high"})
	video := a.publishLayers(false, "q", "h", "f")
	// The SFU reads the full layer once a subscriber receives it.
	waitMarker(t, markers(t, receivedTracks(t, b, "video")["video"]), 'f')

	// The full layer loses five packets, sends two more, then pauses, as
	// a browser does when its bandwidth estimate drops.
	video.pause("f", true)
	time.Sleep(100 * time.Millisecond)
	base := uint16(video.lastSeq["f"].Load())
	missing := []uint16{base + 4, base + 5, base + 6, base + 7, base + 8}
	var nacks atomic.Int32
	go countNacks(t, video.sender, "f", missing, &nacks)
	for _, seq := range []uint16{base + 1, base + 2, base + 3, base + 9, base + 10} {
		require.NoError(t, video.write("f", seq, uint32(seq)*3000, 'f'))
	}

	// pion NACKs every 100 ms: two seconds would be twenty NACKs without
	// a cap.
	time.Sleep(2 * time.Second)
	got := nacks.Load()
	assert.Positive(t, got, "the lost packets are asked for")
	assert.LessOrEqual(t, got, int32(maxNacksPerPacket), "the lost packets are asked for a few times, not forever")
}

func TestSFU_LateRetransmission(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "laptop", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", time.Now().Add(time.Hour)))
	// The subscriber accepts late packets too: they keep their distance
	// to the newest ones on the way out.
	b.subscribe(func(se *webrtc.SettingEngine) { se.SetSRTPReplayProtectionWindow(1024) })
	b.send(map[string]any{"type": sfu.FrameLayer, "id": 2, "user": alice, "device": "laptop", "quality": "high"})
	video := a.publishLayers(false, "q", "h", "f")
	received := markers(t, receivedTracks(t, b, "video")["video"])
	waitMarker(t, received, 'f')

	// A packet of the full layer is lost, a hundred newer ones come, then
	// its retransmission: further behind than pion's default replay
	// window of 64 packets, it still reaches the layer.
	video.pause("f", true)
	time.Sleep(100 * time.Millisecond)
	base := uint16(video.lastSeq["f"].Load())
	for seq := base + 2; seq <= base+101; seq++ {
		require.NoError(t, video.write("f", seq, uint32(seq)*3000, 'f'))
	}
	require.NoError(t, video.write("f", base+1, uint32(base+1)*3000, 'r'))
	waitMarker(t, received, 'r')
}

// countNacks counts the NACKs the publisher receives for a layer that ask
// for one of the missing packets.
func countNacks(t *testing.T, sender *webrtc.RTPSender, rid string, missing []uint16, count *atomic.Int32) {
	for t.Context().Err() == nil {
		pkts, _, err := sender.ReadSimulcastRTCP(rid)
		if err != nil {
			return
		}
		for _, pkt := range pkts {
			nack, ok := pkt.(*rtcp.TransportLayerNack)
			if ok && asksFor(nack, missing) {
				count.Add(1)
			}
		}
	}
}

func asksFor(nack *rtcp.TransportLayerNack, missing []uint16) bool {
	for _, pair := range nack.Nacks {
		for _, seq := range pair.PacketList() {
			if slices.Contains(missing, seq) {
				return true
			}
		}
	}
	return false
}
