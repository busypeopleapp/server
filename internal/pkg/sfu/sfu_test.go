package sfu_test

import (
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
)

func TestSFU_SubprotocolRequired(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	_, resp, err := websocket.DefaultDialer.Dial(ts.url, nil)
	require.Error(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestSFU_OtherPathNotFound(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	dialer := websocket.Dialer{Subprotocols: []string{sfu.Subprotocol}}
	_, resp, err := dialer.Dial(strings.TrimSuffix(ts.url, "/rtc")+"/other", nil)
	require.Error(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestSFU_Join(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	user := types.NewIDV7Random()
	c, joined := ts.join(t, ts.token(t, user, "dev", "video", time.Now().Add(time.Hour)))
	assert.NotEmpty(t, joined.Session)
	assert.Equal(t, int64(1), *joined.Re)
	assert.Empty(t, joined.Participants)

	c.send(map[string]any{"type": sfu.FramePing, "id": 7})
	pong := c.expect(sfu.FramePong)
	assert.Equal(t, int64(7), *pong.Re)
	assert.Len(t, ts.instance.Rooms(), 1)

	c.send(map[string]any{"type": sfu.FrameLeave})
	assert.Equal(t, sfu.CloseNormal, c.closeCode())
	assert.Eventually(t, func() bool { return len(ts.instance.Rooms()) == 0 }, waitFor, 10*time.Millisecond)
}

func TestSFU_JoinTokens(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	user := types.NewIDV7Random()

	t.Run("expired", func(t *testing.T) {
		t.Parallel()
		c := ts.dial(t)
		c.send(
			map[string]any{
				"type":  sfu.FrameJoin,
				"token": ts.token(t, user, "dev", "video", time.Now().Add(-time.Second)),
			},
		)
		assert.Equal(t, sfu.CloseUnauthorized, c.closeCode())
	})
	t.Run("wrongly signed", func(t *testing.T) {
		t.Parallel()
		token := ts.token(t, user, "dev", "video", time.Now().Add(time.Hour))
		c := ts.dial(t)
		c.send(map[string]any{"type": sfu.FrameJoin, "token": token[:len(token)-2] + "xx"})
		assert.Equal(t, sfu.CloseUnauthorized, c.closeCode())
	})
	t.Run("another frame first", func(t *testing.T) {
		t.Parallel()
		c := ts.dial(t)
		c.send(map[string]any{"type": sfu.FramePublishOffer, "id": 3, "sdp": "v=0"})
		f := c.expect(sfu.FrameError)
		assert.Equal(t, sfu.ErrorNotJoined, f.Code)
		assert.Equal(t, int64(3), *f.Re)
		assert.Equal(t, sfu.CloseBadRequest, c.closeCode())
	})
	t.Run("not JSON", func(t *testing.T) {
		t.Parallel()
		c := ts.dial(t)
		require.NoError(t, c.conn.WriteMessage(websocket.TextMessage, []byte("hello")))
		assert.Equal(t, sfu.CloseBadRequest, c.closeCode())
	})
	t.Run("no join in time", func(t *testing.T) {
		t.Parallel()
		c := ts.dial(t)
		assert.Equal(t, sfu.CloseTimeout, c.closeCode())
	})
}

func TestSFU_Refresh(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	user := types.NewIDV7Random()
	c, _ := ts.join(t, ts.token(t, user, "dev", "video", time.Now().Add(time.Hour)))

	c.send(
		map[string]any{
			"type":  sfu.FrameRefresh,
			"token": ts.token(t, user, "dev", "video", time.Now().Add(2*time.Hour)),
		},
	)
	c.send(map[string]any{"type": sfu.FramePing, "id": 2})
	c.expect(sfu.FramePong)

	other := *ts
	other.call = types.NewIDV7Random()
	c.send(
		map[string]any{
			"type":  sfu.FrameRefresh,
			"token": other.token(t, user, "dev", "video", time.Now().Add(time.Hour)),
		},
	)
	assert.Equal(t, sfu.CloseUnauthorized, c.closeCode())
}

func TestSFU_AudioCallRefusesVideo(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	c, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "dev", "audio", time.Now().Add(time.Hour)))
	f := c.publish(webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo)
	assert.Equal(t, sfu.FrameError, f.Type)
	assert.Equal(t, sfu.ErrorKindNotAllowed, f.Code)

	// The session stays open.
	c.send(map[string]any{"type": sfu.FramePing, "id": 9})
	c.expect(sfu.FramePong)
}

func TestSFU_SessionReplaced(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	user := types.NewIDV7Random()
	token := ts.token(t, user, "dev", "video", time.Now().Add(time.Hour))
	first, _ := ts.join(t, token)
	watcher, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "other", "video", time.Now().Add(time.Hour)))

	second, joined := ts.join(t, token)
	assert.Equal(t, sfu.CloseReplaced, first.closeCode())
	assert.Len(t, joined.Participants, 1)
	// The device never left the room.
	watcher.none(sfu.FrameParticipantLeft, 300*time.Millisecond)

	second.send(map[string]any{"type": sfu.FramePing, "id": 1})
	second.expect(sfu.FramePong)
}

func TestSFU_CallEnded(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	token := ts.token(t, types.NewIDV7Random(), "dev", "video", time.Now().Add(time.Hour))
	a, _ := ts.join(t, token)
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "dev", "video", time.Now().Add(time.Hour)))

	ts.endCall(t, "admin")
	assert.Equal(t, sfu.CloseCallEnded, a.closeCode())
	assert.Equal(t, "admin", a.reason)
	assert.Equal(t, sfu.CloseCallEnded, b.closeCode())
	assert.Eventually(t, func() bool { return len(ts.instance.Rooms()) == 0 }, waitFor, 10*time.Millisecond)

	// Its tokens no longer get in.
	c := ts.dial(t)
	c.send(map[string]any{"type": sfu.FrameJoin, "token": token})
	assert.Equal(t, sfu.CloseCallEnded, c.closeCode())
}

func TestSFU_Stop(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	c, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "dev", "video", time.Now().Add(time.Hour)))
	ts.instance.Stop()
	assert.Equal(t, websocket.CloseGoingAway, c.closeCode())
	assert.Equal(t, "SFU is stopping", c.reason)
}

func TestSFU_CallHours(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	claims := func(user types.IDV7, endsAt time.Time) roomtoken.Claims {
		return roomtoken.Claims{User: user, Device: "dev", Kind: "video",
			ExpiresAt: time.Now().Add(time.Hour).Unix(), EndsAt: endsAt.Unix()}
	}
	a, _ := ts.join(t, ts.sign(t, claims(types.NewIDV7Random(), time.Now().Add(time.Hour))))
	// The newest token's end applies.
	b, _ := ts.join(t, ts.sign(t, claims(types.NewIDV7Random(), time.Now().Add(2*time.Second))))

	assert.Equal(t, sfu.CloseCallEnded, a.closeCode())
	assert.Equal(t, sfu.EndQuota, a.reason)
	assert.Equal(t, sfu.CloseCallEnded, b.closeCode())
	assert.Equal(t, callcontrol.QuotaReached{Workspace: ts.workspace, Chat: ts.chat, Call: ts.call},
		received(t, ts.api.quota))
}

func TestSFU_ForwardsAudio(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", time.Now().Add(time.Hour)))
	b, joined := ts.join(t, ts.token(t, bob, "laptop", "video", time.Now().Add(time.Hour)))
	require.Len(t, joined.Participants, 1)
	assert.Equal(t, alice, joined.Participants[0].User)
	assert.Equal(t, bob, a.expect(sfu.FrameParticipantJoined).User)

	a.subscribe()
	b.subscribe()
	answer := a.publish(webrtc.RTPCodecTypeAudio)
	require.Equal(t, sfu.FramePublishAnswer, answer.Type)
	b.publish(webrtc.RTPCodecTypeAudio)

	// Bob hears of Alice's track before the offer that carries it.
	tracks := b.expect(sfu.FrameTracks)
	assert.Equal(t, alice, tracks.User)
	assert.Equal(t, "phone", tracks.Device)
	assert.Equal(t, []sfu.TrackInfo{{ID: "audio", Source: "audio"}}, tracks.Tracks)
	b.expect(sfu.FrameSubscribeOffer)

	for _, c := range []struct {
		client *client
		stream string
	}{{b, alice.String() + "/phone"}, {a, bob.String() + "/laptop"}} {
		select {
		case track := <-c.client.tracks:
			assert.Equal(t, c.stream, track.StreamID())
			assert.Equal(t, "audio", track.ID())
			assert.Equal(t, webrtc.MimeTypeOpus, track.Codec().MimeType)
		case <-time.After(waitFor):
			require.FailNow(t, "no track received")
		}
	}

	a.send(map[string]any{"type": sfu.FrameMute, "source": "audio", "muted": true})
	muted := b.expect(sfu.FrameMuted)
	assert.Equal(t, alice, muted.User)
	assert.True(t, *muted.Muted)

	b.send(
		map[string]any{
			"type":    sfu.FrameLayer,
			"id":      4,
			"user":    types.NewIDV7Random(),
			"device":  "x",
			"quality": "high",
		},
	)
	f := b.expect(sfu.FrameError)
	assert.Equal(t, sfu.ErrorUnknownParticipant, f.Code)
}

func TestSFU_ListenIPs(t *testing.T) {
	t.Parallel()
	host := hostIP(t)
	gathered := func(t *testing.T, listen ...string) []string {
		t.Helper()
		ts := getInstance(t, func(cfg *sfu.Config) { cfg.ListenIPs = listen })
		c, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "web", "audio", time.Now().Add(time.Hour)))
		require.Equal(t, sfu.FramePublishAnswer, c.publish(webrtc.RTPCodecTypeAudio).Type)
		return c.gatheredIPs()
	}
	t.Run("every address by default", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, gathered(t), host)
	})
	t.Run("only those given", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{host}, gathered(t, "2001:db8::1", host))
	})
	t.Run("none of the host", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, gathered(t, "203.0.113.1"))
	})
}

func TestSFU_STUN(t *testing.T) {
	t.Parallel()
	host := hostIP(t)
	for name, tt := range map[string]struct {
		public []string
		asked  bool
	}{
		"asked for the public address":        {nil, true},
		"not asked when the address is known": {[]string{host}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stun, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = stun.Close() })
			ts := getInstance(t, func(cfg *sfu.Config) { cfg.PublicIPs = tt.public })
			ts.config.STUNURLs = []string{"stun:" + stun.LocalAddr().String()}
			ts.instance.Configure(ts.config)
			c, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "web", "audio", time.Now().Add(time.Hour)))
			require.Equal(t, sfu.FramePublishAnswer, c.publish(webrtc.RTPCodecTypeAudio).Type)
			wait := waitFor
			if !tt.asked {
				// Gathering is over: a request would have come already.
				c.gatheredIPs()
				wait = 100 * time.Millisecond
			}
			require.NoError(t, stun.SetReadDeadline(time.Now().Add(wait)))
			_, _, err = stun.ReadFrom(make([]byte, 1500))
			if tt.asked {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, os.ErrDeadlineExceeded)
			}
		})
	}
}

func TestSFU_InvalidListenIP(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.ListenIPs = []string{"localhost"}
	_, err := sfu.New(newAPI(callcontrol.Config{}).dial, nil, cfg, zap.NewNop())
	require.ErrorContains(t, err, `invalid listen address: "localhost"`)
}

func TestSFU_ForwardsVideo(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "laptop", "video", time.Now().Add(time.Hour)))
	b.subscribe()
	require.Equal(t, sfu.FramePublishAnswer, a.publish(webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo).Type)

	got := map[string]string{}
	for len(got) < 2 {
		select {
		case track := <-b.tracks:
			assert.Equal(t, alice.String()+"/phone", track.StreamID())
			got[track.ID()] = track.Codec().MimeType
		case <-time.After(waitFor):
			require.FailNow(t, "missing tracks", "%v", got)
		}
	}
	assert.Equal(t, map[string]string{"audio": webrtc.MimeTypeOpus, "video": webrtc.MimeTypeVP8}, got)
}

func TestSFU_GracePeriod(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	aliceToken := ts.token(t, alice, "phone", "video", time.Now().Add(time.Hour))
	a, _ := ts.join(t, aliceToken)
	b, _ := ts.join(t, ts.token(t, bob, "laptop", "video", time.Now().Add(time.Hour)))

	// Alice's socket drops: she stays for the grace period.
	_ = a.conn.NetConn().Close()
	b.none(sfu.FrameParticipantLeft, 600*time.Millisecond)

	// She comes back in time: she takes her place back.
	_, joined := ts.join(t, aliceToken)
	require.Len(t, joined.Participants, 1)
	b.none(sfu.FrameParticipantJoined, 600*time.Millisecond)

	// Bob's socket drops for good: Alice hears he left after the grace period.
	a2, _ := ts.join(t, aliceToken)
	_ = b.conn.NetConn().Close()
	left := a2.expect(sfu.FrameParticipantLeft)
	assert.Equal(t, bob, left.User)
	assert.Equal(t, "laptop", left.Device)

	// The API hears Bob's device is gone, and only his.
	assert.Equal(t, callcontrol.DeviceLeft{
		Workspace: ts.workspace, Chat: ts.chat, Call: ts.call, User: bob, Device: "laptop",
	}, received(t, ts.api.lost))
	assert.Empty(t, ts.api.lost)
}

func TestSFU_LeaveIsNotPublished(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	a, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "laptop", "video", time.Now().Add(time.Hour)))
	b.send(map[string]any{"type": sfu.FrameLeave})
	a.expect(sfu.FrameParticipantLeft)
	time.Sleep(200 * time.Millisecond)
	assert.Empty(t, ts.api.lost)
}

func TestSFU_CallFull(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	claims := func(user types.IDV7, device string) roomtoken.Claims {
		return roomtoken.Claims{User: user, Device: device, Kind: "video", MaxPeople: 2,
			ExpiresAt: time.Now().Add(time.Hour).Unix()}
	}
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	ts.join(t, ts.sign(t, claims(alice, "phone")))
	ts.join(t, ts.sign(t, claims(bob, "laptop")))

	// A third person does not get in.
	c := ts.dial(t)
	c.send(map[string]any{"type": sfu.FrameJoin, "token": ts.sign(t, claims(types.NewIDV7Random(), "x"))})
	assert.Equal(t, sfu.CloseCallFull, c.closeCode())

	// Another device of someone already in does.
	_, joined := ts.join(t, ts.sign(t, claims(alice, "laptop")))
	assert.Len(t, joined.Participants, 2)
}

func TestSFU_OneScreenAtATime(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, bob, "laptop", "video", time.Now().Add(time.Hour)))
	video := webrtc.RTPCodecTypeVideo

	// The second video section is the screen.
	require.Equal(t, sfu.FramePublishAnswer, a.publish(video, video).Type)
	for {
		if f := b.expect(sfu.FrameTracks); len(f.Tracks) == 2 {
			break
		}
	}

	// Bob shares: Alice is told to stop, Bob sees her screen muted.
	require.Equal(t, sfu.FramePublishAnswer, b.publish(video, video).Type)
	taken := a.expect(sfu.FrameScreenTaken)
	assert.Equal(t, bob, taken.User)
	assert.Equal(t, "laptop", taken.Device)
	muted := b.expect(sfu.FrameMuted)
	assert.Equal(t, alice, muted.User)
	assert.Equal(t, sfu.SourceScreen, muted.Source)
	assert.True(t, *muted.Muted)

	// Alice shares again: Bob is told to stop.
	a.send(map[string]any{"type": sfu.FrameMute, "source": sfu.SourceScreen, "muted": false})
	taken = b.expect(sfu.FrameScreenTaken)
	assert.Equal(t, alice, taken.User)
	muted = a.expect(sfu.FrameMuted)
	assert.Equal(t, bob, muted.User)
	assert.True(t, *muted.Muted)

	// Turning a camera on takes nothing.
	b.send(map[string]any{"type": sfu.FrameMute, "source": sfu.SourceVideo, "muted": false})
	a.none(sfu.FrameScreenTaken, 200*time.Millisecond)
}

// receivedTracks waits for the tracks a subscriber receives, by id.
func receivedTracks(t *testing.T, c *client, ids ...string) map[string]*webrtc.TrackRemote {
	t.Helper()
	got := map[string]*webrtc.TrackRemote{}
	for len(got) < len(ids) {
		select {
		case track := <-c.tracks:
			got[track.ID()] = track
		case <-time.After(waitFor):
			require.FailNow(t, "missing tracks", "%v", got)
		}
	}
	return got
}

func TestSFU_PausedLayer(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a, _ := ts.join(t, ts.token(t, alice, "phone", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "laptop", "video", time.Now().Add(time.Hour)))
	b.subscribe()
	b.send(map[string]any{"type": sfu.FrameLayer, "id": 2, "user": alice, "device": "phone", "quality": "high"})
	video := a.publishLayers(false, "q", "h", "f")
	received := markers(t, receivedTracks(t, b, "video")["video"])
	waitMarker(t, received, 'f')

	// The browser pauses the full layer: the track moves to the half one.
	video.pause("f", true)
	waitMarker(t, received, 'h')

	// The full layer sends again: the track waits for it to keep sending,
	// then goes back to it.
	video.pause("f", false)
	noMarker(t, received, 'f', 500*time.Millisecond)
	waitMarker(t, received, 'f')
}

func TestSFU_PausedSingleLayer(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	a, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", time.Now().Add(time.Hour)))
	b, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "laptop", "video", time.Now().Add(time.Hour)))
	b.subscribe()
	video := a.publishLayers(true, "")
	tracks := receivedTracks(t, b, "audio", "video")
	received := markers(t, tracks["video"])
	waitMarker(t, received, 'v')

	// A video without simulcast has no other layer: it is forwarded again
	// when it sends again, and the audio is not touched meanwhile.
	video.pause("", true)
	time.Sleep(1500 * time.Millisecond)
	for range 10 {
		_, _, err := tracks["audio"].ReadRTP()
		require.NoError(t, err)
	}
	video.pause("", false)
	waitMarker(t, received, 'v')
}

func TestSFU_GuestRemoved(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	guest := types.NewIDV7Random()
	token := func(issued time.Time) string {
		return ts.sign(t, roomtoken.Claims{
			User: guest, Device: "web", Kind: "video", Guest: true, IssuedAt: issued.UnixMilli(),
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		})
	}
	member, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", time.Now().Add(time.Hour)))
	given := token(time.Now())
	c, _ := ts.join(t, given)

	ts.api.tell(t, callcontrol.TypeGuestRemoved, callcontrol.GuestRemoved{
		Call: ts.call, Guest: guest, IssuedBefore: time.Now().UnixMilli(),
	})
	assert.Equal(t, sfu.CloseRemoved, c.closeCode())
	assert.Equal(t, guest, member.expect(sfu.FrameParticipantLeft).User)

	// The token they were given before opens nothing any more.
	again := ts.dial(t)
	again.send(map[string]any{"type": sfu.FrameJoin, "token": given})
	assert.Equal(t, sfu.CloseRemoved, again.closeCode())

	// Invited again, they get a new one.
	ts.join(t, token(time.Now().Add(2*time.Second)))
}

func TestSFU_GuestLeft(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	guest := types.NewIDV7Random()
	token := func(issued time.Time) string {
		return ts.sign(t, roomtoken.Claims{
			User: guest, Device: "web", Kind: "video", Guest: true, IssuedAt: issued.UnixMilli(),
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		})
	}
	left := func(at time.Time) {
		t.Helper()
		ts.api.tell(t, callcontrol.TypeDeviceRemoved, callcontrol.DeviceRemoved{
			Call: ts.call, Guest: guest, Device: "web", IssuedBefore: at.UnixMilli(),
		})
	}
	now := time.Now()
	member, _ := ts.join(t, ts.token(t, types.NewIDV7Random(), "phone", "video", now.Add(time.Hour)))
	first := token(now)
	c, _ := ts.join(t, first)

	// They told the API they left, but kept the socket.
	left(now.Add(time.Millisecond))
	assert.Equal(t, sfu.CloseUnauthorized, c.closeCode())
	assert.Equal(t, guest, member.expect(sfu.FrameParticipantLeft).User)
	again := ts.dial(t)
	again.send(map[string]any{"type": sfu.FrameJoin, "token": first})
	assert.Equal(t, sfu.CloseUnauthorized, again.closeCode())

	// Back with another token: told late of when they left, they stay.
	back, _ := ts.join(t, token(now.Add(5*time.Millisecond)))
	left(now.Add(2 * time.Millisecond))
	back.send(map[string]any{"type": sfu.FramePing})
	back.expect(sfu.FramePong)
}
