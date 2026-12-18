package sfu_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
)

func TestSFU_NoSwitchOnLateKeyframe(t *testing.T) {
	t.Parallel()
	s := switchingToFull(t)

	// The retransmitted start of an old keyframe of the full layer comes
	// while the track waits for one: it does not switch on it.
	require.NoError(t, s.video.writeFull(s.lost, s.lost.ts(), 's', true))
	s.noFrame('s', 500*time.Millisecond)

	// The next live keyframe switches, right after the last packet sent.
	s.deltas.keyframe.Store(true)
	k := s.waitFrame('k')
	s.continues(s.previousLive(k), k)
}

func TestSFU_LatePacketsAfterSwitch(t *testing.T) {
	t.Parallel()
	s := switchingToFull(t)
	s.deltas.keyframe.Store(true)
	k := s.waitFrame('k')
	s.continues(s.previousLive(k), k)

	// The full layer loses a packet after the switch.
	s.deltas.skip.Store(true)
	require.Eventually(t, func() bool { return s.deltas.skipped.Load() != 0 }, waitFor, 10*time.Millisecond)
	hole := seqNum(s.deltas.skipped.Load())

	// A late packet from before the switch is dropped: its place went to
	// the previous layer. One from after it is forwarded where it
	// belongs, behind the newest; the live packets go on from the last.
	require.NoError(t, s.video.writeFull(s.lost, s.lost.ts(), 'o', true))
	require.NoError(t, s.video.writeFull(hole, hole.ts(), 's', false))
	late := s.waitFrame('s')
	s.noFrame('o', 0)
	assert.Equal(t, k.seq+uint16(hole)-uint16(s.deltas.keyframeSeq.Load()), late.seq,
		"the late packet keeps its distance to the keyframe")
	s.waitFrame('d')
	s.liveAfter(k, late.seq)
}

func TestSFU_LatePacketsDoNotResumeLayer(t *testing.T) {
	t.Parallel()
	s := newSwitching(t)

	// The full layer loses thirty packets, sends ten more, then pauses:
	// the track moves to the half layer.
	base := s.pauseFull()
	for seq := base + 31; seq <= base+40; seq++ {
		require.NoError(t, s.video.writeFull(seqNum(seq), seqNum(seq).ts(), 'f', true))
	}
	s.waitFrame('h')
	var plis atomic.Int32
	go countPLIs(t, s.video.sender, "f", &plis)
	// The requests read first came before: the track wanted the layer.
	time.Sleep(200 * time.Millisecond)
	before := plis.Load()

	// Their retransmissions trickle in for three seconds, past the resume
	// hold: the layer is not taken as sending again, so the track does
	// not want it back and asks it for no keyframe.
	for seq := base + 1; seq <= base+30; seq++ {
		require.NoError(t, s.video.writeFull(seqNum(seq), seqNum(seq).ts(), 's', true))
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(time.Second)
	assert.Equal(t, before, plis.Load(), "no keyframe is asked of the paused layer")
	s.noFrame('s', 0)
}

// seqNum is a sequence number of the test layers; its timestamp follows
// it, 3000 ticks a packet.
type seqNum uint16

func (s seqNum) ts() uint32 {
	return uint32(s) * 3000
}

// frame is a packet of a forwarded video, as its subscriber receives it.
type frame struct {
	seq  uint16
	ts   uint32
	mark byte
}

// switching is a subscriber of a video in three layers that asked for the
// full one.
type switching struct {
	t        *testing.T
	video    *layers
	received <-chan frame
	// seen are the frames received so far, in order.
	seen []frame
	// lost is a keyframe start of the full layer that never came.
	lost   seqNum
	deltas *deltas
}

func newSwitching(t *testing.T) *switching {
	t.Helper()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "laptop", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", time.Now().Add(time.Hour)))
	// These tests last longer than the sockets' silence timeout.
	a.keepAlive()
	b.keepAlive()
	// The subscriber takes every packet the SFU sends, late or repeated
	// ones too, so that the tests see them all.
	b.subscribe(func(se *webrtc.SettingEngine) { se.DisableSRTPReplayProtection(true) })
	b.send(map[string]any{"type": sfu.FrameLayer, "id": 2, "user": alice, "device": "laptop", "quality": "high"})
	s := &switching{t: t, video: a.publishLayers(false, "q", "h", "f")}
	s.received = frames(t, receivedTracks(t, b, "video")["video"])
	s.waitFrame('f')
	return s
}

// switchingToFull leaves the track forwarding the half layer while it
// wants the full one again: the full layer lost a keyframe start, paused,
// and now sends packets that start no keyframe.
func switchingToFull(t *testing.T) *switching {
	t.Helper()
	s := newSwitching(t)
	base := s.pauseFull()
	s.lost = seqNum(base + 1)
	for seq := base + 2; seq <= base+5; seq++ {
		require.NoError(t, s.video.writeFull(seqNum(seq), seqNum(seq).ts(), 'f', true))
	}
	s.waitFrame('h')
	var plis atomic.Int32
	go countPLIs(t, s.video.sender, "f", &plis)
	// The requests read first came before: the track wanted the layer.
	time.Sleep(200 * time.Millisecond)
	before := plis.Load()

	// The full layer sends again: past the resume hold, the track wants it
	// back and asks it for a keyframe, which it waits for.
	s.deltas = &deltas{}
	go s.deltas.send(t, s.video, seqNum(base+6))
	require.Eventually(t, func() bool { return plis.Load() > before }, waitFor, 10*time.Millisecond,
		"the track wants the full layer back")
	return s
}

// pauseFull stops the full layer's own packets; the test sends them from
// the sequence number returned on.
func (s *switching) pauseFull() uint16 {
	s.video.pause("f", true)
	time.Sleep(100 * time.Millisecond)
	return uint16(s.video.lastSeq["f"].Load())
}

// waitFrame waits for a frame with a marker.
func (s *switching) waitFrame(mark byte) frame {
	s.t.Helper()
	deadline := time.After(waitFor)
	for {
		select {
		case f := <-s.received:
			s.seen = append(s.seen, f)
			if f.mark == mark {
				return f
			}
		case <-deadline:
			tail := s.seen[max(0, len(s.seen)-40):]
			marks := make([]byte, 0, len(tail))
			for _, f := range tail {
				marks = append(marks, f.mark)
			}
			require.FailNow(s.t, fmt.Sprintf("no packet marked %q; last ones: %s", mark, marks))
		}
	}
}

// noFrame checks that no frame with a marker comes for a while, nor came
// before.
func (s *switching) noFrame(mark byte, d time.Duration) {
	s.t.Helper()
	deadline := time.After(d)
	for {
		for _, f := range s.seen {
			require.NotEqual(s.t, mark, f.mark, "a packet marked %q came", mark)
		}
		select {
		case f := <-s.received:
			s.seen = append(s.seen, f)
		case <-deadline:
			return
		}
	}
}

// previousLive is the live frame received before one: not a late one.
func (s *switching) previousLive(f frame) frame {
	s.t.Helper()
	for n := len(s.seen) - 1; n > 0; n-- {
		if s.seen[n] == f {
			for m := n - 1; m >= 0; m-- {
				if s.seen[m].mark != 's' {
					return s.seen[m]
				}
			}
		}
	}
	require.FailNow(s.t, "no live frame before")
	return frame{}
}

// liveAfter checks that the live frames from first on follow each other,
// but across the place a late frame filled.
func (s *switching) liveAfter(first frame, filled uint16) {
	s.t.Helper()
	at := slices.Index(s.seen, first)
	require.GreaterOrEqual(s.t, at, 0)
	prev := first
	for _, f := range s.seen[at+1:] {
		if f.mark == 's' {
			continue
		}
		if prev.seq+1 != filled {
			assert.Equal(s.t, prev.seq+1, f.seq, "the live packets go on from the last one")
		} else {
			assert.Equal(s.t, prev.seq+2, f.seq, "the live packets go on across the lost one")
		}
		prev = f
	}
}

// continues checks that the first frame of a switch follows the last one
// before it: the next sequence number, a timestamp a little later.
func (s *switching) continues(before, first frame) {
	s.t.Helper()
	assert.Equal(s.t, before.seq+1, first.seq, "the sequence numbers go on")
	elapsed := int32(first.ts - before.ts)
	assert.Positive(s.t, elapsed, "the timestamps go on")
	assert.Less(s.t, elapsed, int32(90000), "the timestamps do not jump")
}

// deltas sends packets of the full layer that start no keyframe, every
// 33 ms, until the test ends. Once keyframe is set, the next one starts a
// keyframe, marked 'k', and keyframeSeq is its sequence number. Once skip
// is set, the next one is lost: not sent, and skipped is its sequence
// number.
type deltas struct {
	keyframe    atomic.Bool
	keyframeSeq atomic.Uint32
	skip        atomic.Bool
	skipped     atomic.Uint32
}

func (d *deltas) send(t *testing.T, video *layers, from seqNum) {
	ticker := time.NewTicker(33 * time.Millisecond)
	defer ticker.Stop()
	for seq := from; ; seq++ {
		select {
		case <-ticker.C:
		case <-t.Context().Done():
			return
		}
		if d.skip.CompareAndSwap(true, false) {
			d.skipped.Store(uint32(seq))
			continue
		}
		mark, key := byte('d'), false
		if d.keyframe.CompareAndSwap(true, false) {
			mark, key = 'k', true
			d.keyframeSeq.Store(uint32(seq))
		}
		if video.writeFull(seq, seq.ts(), mark, key) != nil {
			return
		}
	}
}

// writeFull sends a VP8 packet of the full layer, ending with a marker,
// that starts a keyframe or not; unlike write, it leaves lastSeq alone.
func (l *layers) writeFull(seq seqNum, ts uint32, mark byte, keyframe bool) error {
	// A VP8 payload descriptor starting partition 0, then a frame tag
	// whose low bit is clear for a keyframe.
	payload := make([]byte, 64)
	payload[0] = 0x10
	if !keyframe {
		payload[1] = 0x01
	}
	payload[len(payload)-1] = mark
	pkt := &rtp.Packet{Version: 2, Marker: true, SequenceNumber: uint16(seq), Timestamp: ts, Payload: payload}
	_ = pkt.Header.SetExtension(l.midID, []byte(l.mid))
	_ = pkt.Header.SetExtension(l.ridID, []byte("f"))
	return l.tracks["f"].WriteRTP(pkt)
}

// frames reads a received video and yields its packets.
func frames(t *testing.T, track *webrtc.TrackRemote) <-chan frame {
	out := make(chan frame, 256)
	go func() {
		for {
			pkt, _, err := track.ReadRTP()
			if err != nil || len(pkt.Payload) == 0 {
				return
			}
			select {
			case out <- frame{seq: pkt.SequenceNumber, ts: pkt.Timestamp, mark: pkt.Payload[len(pkt.Payload)-1]}:
			case <-t.Context().Done():
				return
			}
		}
	}()
	return out
}

// keepAlive pings the SFU every second until the test ends.
func (c *client) keepAlive() {
	data, err := json.Marshal(map[string]any{"type": sfu.FramePing, "id": 0})
	require.NoError(c.t, err)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c.mu.Lock()
				_ = c.conn.WriteMessage(websocket.TextMessage, data)
				c.mu.Unlock()
			case <-c.t.Context().Done():
				return
			}
		}
	}()
}

// countPLIs counts the keyframe requests the publisher receives for a
// layer.
func countPLIs(t *testing.T, sender *webrtc.RTPSender, rid string, count *atomic.Int32) {
	for t.Context().Err() == nil {
		pkts, _, err := sender.ReadSimulcastRTCP(rid)
		if err != nil {
			return
		}
		for _, pkt := range pkts {
			if _, ok := pkt.(*rtcp.PictureLossIndication); ok {
				count.Add(1)
			}
		}
	}
}
