package sfu_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/sfu"
)

// hears checks that packets of a track keep coming.
func hears(t *testing.T, track *webrtc.TrackRemote) {
	t.Helper()
	got := make(chan error, 1)
	go func() {
		for range 20 {
			if _, _, err := track.ReadRTP(); err != nil {
				got <- err
				return
			}
		}
		got <- nil
	}()
	select {
	case err := <-got:
		require.NoError(t, err)
	case <-time.After(waitFor):
		require.FailNow(t, "the media stopped")
	}
}

func TestSFU_WaitsForItsConfiguration(t *testing.T) {
	t.Parallel()
	a := newAPI(callcontrol.Config{})
	a.down = true
	i, err := sfu.New(a.dial, nil, testConfig(), zap.NewNop())
	require.NoError(t, err)
	i.Start()
	t.Cleanup(i.Stop)
	w := httptest.NewRecorder()
	i.Handler().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestSFU_TokenOfAnotherNode(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	other := *ts
	other.config.Node = types.NewIDV7Random()
	c := ts.dial(t)
	c.send(map[string]any{
		"type":  sfu.FrameJoin,
		"token": other.token(t, types.NewIDV7Random(), "web", "video", time.Now().Add(time.Hour)),
	})
	assert.Equal(t, sfu.CloseUnauthorized, c.closeCode())
}

func TestSFU_MetricsConfiguration(t *testing.T) {
	t.Parallel()
	served := exporter.Config{Enabled: true, Listen: ":9201", AllowedIPs: "10.0.0.0/8", Token: "t", Prefix: "p"}
	for name, own := range map[string]string{"of the settings": "", "of its own": "127.0.0.1:9300"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := served
			if own != "" {
				want.Listen = own
			}
			m := mocks.NewMetrics(t)
			m.EXPECT().Apply(mock.Anything, want).Once()
			cfg := testConfig()
			cfg.MetricsListen = own
			i, err := sfu.New(newAPI(callcontrol.Config{}).dial, m, cfg, zap.NewNop())
			require.NoError(t, err)
			i.Configure(callcontrol.Config{Metrics: callcontrol.Metrics(served)})
		})
	}
}

func TestSFU_RoomsAreTold(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	user := types.NewIDV7Random()
	c, _ := ts.join(t, ts.token(t, user, "web", "video", time.Now().Add(time.Hour)))
	assert.Equal(t, callcontrol.TypeRoomOpened, received(t, ts.api.rooms))
	assert.Equal(t, []callcontrol.Room{{
		Workspace: ts.workspace, Call: ts.call, Devices: []callcontrol.Device{{User: user, Device: "web"}},
	}}, ts.instance.Rooms())
	load := ts.instance.Load()
	assert.Equal(t, int64(1), *load.Rooms)
	assert.Equal(t, int64(1), *load.Devices)
	assert.Nil(t, load.Relays)
	c.send(map[string]any{"type": sfu.FrameLeave})
	assert.Equal(t, callcontrol.TypeRoomClosed, received(t, ts.api.rooms))
}

func TestSFU_ChannelCut(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	hour := time.Now().Add(time.Hour)
	alice, bob, guest := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", hour))
	b, _ := ts.join(t, ts.token(t, bob, "laptop", "video", hour))
	b.subscribe()
	require.Equal(t, sfu.FramePublishAnswer, a.publish(webrtc.RTPCodecTypeAudio).Type)
	audio := receivedTracks(t, b, "audio")["audio"]
	hears(t, audio)

	ts.api.cut()
	// The call goes on, and people still get in.
	hears(t, audio)
	g, _ := ts.join(t, ts.sign(t, roomtoken.Claims{
		User:      guest,
		Device:    "web",
		Kind:      "video",
		Guest:     true,
		IssuedAt:  time.Now().UnixMilli(),
		ExpiresAt: hour.Unix(),
	}))
	// A device lost for good, which the API hears about later, and one that
	// came back meanwhile, which it must not.
	lostToken := ts.token(t, types.NewIDV7Random(), "tablet", "video", hour)
	lost, _ := ts.join(t, lostToken)
	gone := types.NewIDV7Random()
	d, _ := ts.join(t, ts.token(t, gone, "tablet", "video", hour))
	_ = lost.conn.NetConn().Close()
	_ = d.conn.NetConn().Close()
	b.expect(sfu.FrameParticipantLeft)
	b.expect(sfu.FrameParticipantLeft)
	ts.join(t, lostToken)
	hears(t, audio)
	assert.Empty(t, ts.api.lost)

	// Meanwhile the guest lost access.
	ts.api.restore(func(w *callcontrol.Welcome) {
		w.RemovedDevices = []callcontrol.DeviceRemoved{{
			Call: ts.call, Guest: guest, Device: "web", IssuedBefore: time.Now().UnixMilli(),
		}}
	})
	hello := received(t, ts.api.hellos)
	require.Len(t, hello.Rooms, 1)
	assert.Len(t, hello.Rooms[0].Devices, 4, "Alice, Bob, the guest and the device that came back")
	assert.Equal(t, sfu.CloseUnauthorized, g.closeCode())
	assert.Equal(t, gone, received(t, ts.api.lost).User)
	assert.Empty(t, ts.api.lost)
	hears(t, audio)

	// A call that ended during a cut ends when the channel is back.
	ts.api.cut()
	ts.api.restore(func(w *callcontrol.Welcome) {
		w.EndedCalls = []callcontrol.CallEnded{{Call: ts.call, Reason: "admin"}}
	})
	assert.Equal(t, sfu.CloseCallEnded, a.closeCode())
	assert.Equal(t, "admin", a.reason)
	assert.Equal(t, sfu.CloseCallEnded, b.closeCode())
}

func TestSFU_KeyRotation(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	hour := time.Now().Add(time.Hour)
	alice := types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", hour))

	// Both keys work while the new one spreads.
	old := *ts
	ts.signer = newSigner("r2")
	ts.config.RoomKeys = keysOf(ts.signer, old.signer)
	ts.api.tell(t, callcontrol.TypeConfig, ts.config)
	ts.join(t, old.token(t, types.NewIDV7Random(), "web", "video", hour))
	a.send(map[string]any{"type": sfu.FrameRefresh, "token": ts.token(t, alice, "phone", "video", hour)})
	a.send(map[string]any{"type": sfu.FramePing, "id": 2})
	a.expect(sfu.FramePong)

	// The old one ends: who renewed their token stays.
	ts.config.RoomKeys = keysOf(ts.signer)
	ts.api.tell(t, callcontrol.TypeConfig, ts.config)
	a.send(map[string]any{"type": sfu.FramePing, "id": 3})
	a.expect(sfu.FramePong)
}

func TestSFU_KeyDropped(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	hour := time.Now().Add(time.Hour)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", hour))
	b, _ := ts.join(t, ts.token(t, bob, "laptop", "video", hour))
	b.subscribe()
	require.Equal(t, sfu.FramePublishAnswer, a.publish(webrtc.RTPCodecTypeAudio).Type)
	receivedTracks(t, b, "audio")
	a.send(map[string]any{"type": sfu.FrameMute, "source": sfu.SourceAudio, "muted": true})
	b.expect(sfu.FrameMuted)

	forged := ts.token(t, types.NewIDV7Random(), "spy", "video", time.Now().Add(1000*time.Hour))
	spy, _ := ts.join(t, forged)
	ts.signer = newSigner("r2")
	ts.config.RoomKeys = keysOf(ts.signer)
	ts.api.tell(t, callcontrol.TypeConfig, ts.config)
	for _, c := range []*client{a, b, spy} {
		assert.Equal(t, sfu.CloseUnauthorized, c.closeCode())
	}
	assert.Len(t, ts.instance.Rooms(), 1, "the room waits for them")

	// They come back with another token, as they were; a forged one does not
	// open anything any more.
	b2, joined := ts.join(t, ts.token(t, bob, "laptop", "video", hour))
	muted := false
	for _, p := range joined.Participants {
		if p.User == alice {
			muted = len(p.Tracks) == 1 && p.Tracks[0].Muted
		}
	}
	assert.True(t, muted, "Alice is still there, muted")
	ts.join(t, ts.token(t, alice, "phone", "video", hour))
	again := ts.dial(t)
	again.send(map[string]any{"type": sfu.FrameJoin, "token": forged})
	assert.Equal(t, sfu.CloseUnauthorized, again.closeCode())

	// Only the spy is gone, after the grace time.
	assert.Equal(t, "spy", b2.expect(sfu.FrameParticipantLeft).Device)
	assert.Equal(t, "spy", received(t, ts.api.lost).Device)
	b2.none(sfu.FrameParticipantLeft, 300*time.Millisecond)
}
