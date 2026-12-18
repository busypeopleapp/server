package sfu_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/sfu"
)

const secret = "room-secret"

// waitFor bounds every wait of the tests.
const waitFor = 10 * time.Second

type testSFU struct {
	instance *sfu.Instance
	url      string
	broker   *mocks.Broker
	// chatEvent is the broker handler the SFU registered.
	chatEvent    broker.MessageHandler
	guestRemoved broker.MessageHandler
	callEnded    broker.MessageHandler
	call         types.IDV7
	chat         types.IDV7
	workspace    types.IDV7
	// published are the messages the SFU published.
	published chan messages.Message
}

func getInstance(t *testing.T) *testSFU {
	t.Helper()
	sts := mocks.NewSettings(t)
	sts.EXPECT().GetString(mock.Anything, chats.SettingsCategory, chats.SettingsCallSFUSecret).
		Return(secret, nil).Maybe()
	sts.EXPECT().GetString(mock.Anything, chats.SettingsCategory, chats.SettingsCallSFUURL).
		Return("wss://sfu.example.com/rtc", nil).Maybe()
	sts.EXPECT().GetString(mock.Anything, chats.SettingsCategory, chats.SettingsCallICEURLs).
		Return("", nil).Maybe()
	brk := mocks.NewBroker(t)
	ts := &testSFU{
		broker:    brk,
		call:      types.NewIDV7Random(),
		chat:      types.NewIDV7Random(),
		workspace: types.NewIDV7Random(),
		published: make(chan messages.Message, 16),
	}
	brk.EXPECT().Publish(mock.Anything, broker.ChannelNormal, mock.Anything).
		RunAndReturn(func(_ context.Context, _ broker.Channel, msg messages.Message, _ ...broker.PublishOption) (
			types.IDV7, error,
		) {
			ts.published <- msg
			return types.NewIDV7Random(), nil
		}).Maybe()
	brk.EXPECT().RegisterHandler(mock.Anything, broker.ChannelChat, messages.TypeChatEvent, mock.Anything).
		Run(func(_ string, _ broker.Channel, _ messages.Type, h broker.MessageHandler) { ts.chatEvent = h }).
		Return(nil)
	brk.EXPECT().UnregisterHandler(mock.Anything, broker.ChannelChat, messages.TypeChatEvent).Maybe()
	brk.EXPECT().RegisterHandler(mock.Anything, broker.ChannelChat, messages.TypeCallGuestRemoved, mock.Anything).
		Run(func(_ string, _ broker.Channel, _ messages.Type, h broker.MessageHandler) { ts.guestRemoved = h }).
		Return(nil)
	brk.EXPECT().UnregisterHandler(mock.Anything, broker.ChannelChat, messages.TypeCallGuestRemoved).Maybe()
	brk.EXPECT().RegisterHandler(mock.Anything, broker.ChannelChat, messages.TypeCallEnded, mock.Anything).
		Run(func(_ string, _ broker.Channel, _ messages.Type, h broker.MessageHandler) { ts.callEnded = h }).
		Return(nil)
	brk.EXPECT().UnregisterHandler(mock.Anything, broker.ChannelChat, messages.TypeCallEnded).Maybe()
	brk.EXPECT().Subscribe(mock.Anything, broker.ChannelChat, mock.Anything).Return(nil).Maybe()
	brk.EXPECT().Unsubscribe(mock.Anything, broker.ChannelChat, mock.Anything).Return(nil).Maybe()

	cfg := sfu.Config{
		UDPPortMin: 40000,
		UDPPortMax: 40999,
		Timings: sfu.Timings{
			Join:       time.Second,
			Silence:    5 * time.Second,
			Grace:      time.Second,
			ICERestart: time.Second,
			MaxCall:    time.Hour,
			Speaking:   100 * time.Millisecond,
		},
	}
	instance, err := sfu.New(sts, brk, cfg, zap.NewNop())
	require.NoError(t, err)
	require.NoError(t, instance.Start())
	server := httptest.NewServer(instance.Handler())
	t.Cleanup(func() {
		instance.Stop()
		server.Close()
	})
	ts.instance = instance
	ts.url = "ws" + strings.TrimPrefix(server.URL, "http") + "/rtc"
	return ts
}

// token signs a room token of the test call.
func (ts *testSFU) token(t *testing.T, user types.IDV7, device, kind string, expires time.Time) string {
	t.Helper()
	return ts.sign(t, chats.RoomClaims{User: user, Device: device, Kind: kind, ExpiresAt: expires.Unix()})
}

// sign signs room claims for the test call.
func (ts *testSFU) sign(t *testing.T, c chats.RoomClaims) string {
	t.Helper()
	c.Workspace, c.Chat, c.Call = ts.workspace, ts.chat, ts.call
	token, err := chats.SignRoomToken(secret, c)
	require.NoError(t, err)
	return token
}

// endCall delivers the call.ended event of the test call, ended for a
// reason.
func (ts *testSFU) endCall(t *testing.T, reason string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"id": ts.call, "end_reason": reason})
	require.NoError(t, err)
	env, err := messages.NewEnvelope(string(broker.ChannelChat),
		messages.NewChatEvent(ts.workspace, ts.chat, 1, chats.EventCallEnded, data, nil, nil), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, ts.chatEvent(t.Context(), nil, env))
}

// client is a browser: a signaling socket, and once media starts, its
// publish and subscribe connections.
type client struct {
	t      *testing.T
	conn   *websocket.Conn
	frames chan sfu.OutFrame
	closed chan int
	// reason is the close reason, set before closed is.
	reason string
	// stash keeps the frames read while waiting for others.
	stash []sfu.OutFrame

	mu       sync.Mutex
	pub, sub *webrtc.PeerConnection
	tracks   chan *webrtc.TrackRemote
	nextID   int64
}

func (ts *testSFU) dial(t *testing.T) *client {
	t.Helper()
	dialer := websocket.Dialer{Subprotocols: []string{sfu.Subprotocol}, HandshakeTimeout: waitFor}
	conn, resp, err := dialer.Dial(ts.url, nil)
	require.NoError(t, err)
	_ = resp.Body.Close()
	c := &client{
		t:      t,
		conn:   conn,
		frames: make(chan sfu.OutFrame, 256),
		closed: make(chan int, 1),
		tracks: make(chan *webrtc.TrackRemote, 8),
	}
	go c.read()
	t.Cleanup(func() {
		_ = conn.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, pc := range []*webrtc.PeerConnection{c.pub, c.sub} {
			if pc != nil {
				_ = pc.Close()
			}
		}
	})
	return c
}

// join dials and joins with a token; returns the joined frame.
func (ts *testSFU) join(t *testing.T, token string) (*client, sfu.OutFrame) {
	t.Helper()
	c := ts.dial(t)
	c.send(map[string]any{"type": sfu.FrameJoin, "id": 1, "token": token})
	return c, c.expect(sfu.FrameJoined)
}

func (c *client) read() {
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			code := 0
			if closeErr, ok := errors.AsType[*websocket.CloseError](err); ok {
				code, c.reason = closeErr.Code, closeErr.Text
			}
			c.closed <- code
			close(c.frames)
			return
		}
		var f sfu.OutFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		switch f.Type {
		case sfu.FrameCandidate:
			c.candidate(f)
		case sfu.FrameSubscribeOffer:
			c.answer(f)
			c.frames <- f
		default:
			c.frames <- f
		}
	}
}

func (c *client) send(v any) {
	c.t.Helper()
	data, err := json.Marshal(v)
	require.NoError(c.t, err)
	c.mu.Lock()
	defer c.mu.Unlock()
	require.NoError(c.t, c.conn.WriteMessage(websocket.TextMessage, data))
}

// expect waits for a frame of a type; the others wait for later.
func (c *client) expect(frameTypes ...string) sfu.OutFrame {
	c.t.Helper()
	for n, f := range c.stash {
		if slices.Contains(frameTypes, f.Type) {
			c.stash = slices.Delete(c.stash, n, n+1)
			return f
		}
	}
	deadline := time.After(waitFor)
	for {
		select {
		case f, ok := <-c.frames:
			require.True(c.t, ok, "socket closed while waiting for %v", frameTypes)
			if slices.Contains(frameTypes, f.Type) {
				return f
			}
			c.stash = append(c.stash, f)
		case <-deadline:
			require.FailNow(c.t, fmt.Sprintf("no %v frame", frameTypes))
		}
	}
}

// none checks that no frame of a type comes for a while.
func (c *client) none(frameType string, d time.Duration) {
	c.t.Helper()
	for _, f := range c.stash {
		require.NotEqual(c.t, frameType, f.Type)
	}
	deadline := time.After(d)
	for {
		select {
		case f, ok := <-c.frames:
			if !ok {
				return
			}
			require.NotEqual(c.t, frameType, f.Type)
		case <-deadline:
			return
		}
	}
}

// closeCode waits for the socket to close, and returns its close code.
func (c *client) closeCode() int {
	c.t.Helper()
	select {
	case code := <-c.closed:
		return code
	case <-time.After(waitFor):
		require.FailNow(c.t, "socket still open")
		return 0
	}
}

// publish opens the publish connection with a track per kind, offers it,
// and applies the answer. Audio is sent until the test ends.
func (c *client) publish(kinds ...webrtc.RTPCodecType) sfu.OutFrame {
	c.t.Helper()
	pub, err := webrtc.NewPeerConnection(webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle})
	require.NoError(c.t, err)
	c.mu.Lock()
	c.pub = pub
	c.mu.Unlock()
	pub.OnICECandidate(c.trickle(sfu.PCPublish))
	for _, kind := range kinds {
		codec := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}
		if kind == webrtc.RTPCodecTypeVideo {
			codec = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}
		}
		track, trackErr := webrtc.NewTrackLocalStaticSample(codec, kind.String(), "stream")
		require.NoError(c.t, trackErr)
		_, err = pub.AddTransceiverFromTrack(track,
			webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
		require.NoError(c.t, err)
		go sendFrames(c.t, track, kind)
	}
	offer, err := pub.CreateOffer(nil)
	require.NoError(c.t, err)
	require.NoError(c.t, pub.SetLocalDescription(offer))
	c.nextID++
	c.send(map[string]any{"type": sfu.FramePublishOffer, "id": c.nextID, "sdp": offer.SDP})
	f := c.expect(sfu.FrameError, sfu.FramePublishAnswer)
	if f.Type == sfu.FramePublishAnswer {
		require.NoError(
			c.t,
			pub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: f.SDP}),
		)
	}
	return f
}

// subscribe opens the subscribe connection, which answers the SFU's
// offers and collects the tracks it receives. settings change its
// setting engine; it has pion's default codecs and interceptors.
func (c *client) subscribe(settings ...func(*webrtc.SettingEngine)) {
	c.t.Helper()
	m := &webrtc.MediaEngine{}
	require.NoError(c.t, m.RegisterDefaultCodecs())
	registry := &interceptor.Registry{}
	require.NoError(c.t, webrtc.RegisterDefaultInterceptors(m, registry))
	var se webrtc.SettingEngine
	for _, set := range settings {
		set(&se)
	}
	sub, err := webrtc.NewAPI(
		webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(registry), webrtc.WithSettingEngine(se),
	).NewPeerConnection(webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle})
	require.NoError(c.t, err)
	sub.OnICECandidate(c.trickle(sfu.PCSubscribe))
	sub.OnTrack(func(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { c.tracks <- t })
	c.mu.Lock()
	c.sub = sub
	c.mu.Unlock()
}

func (c *client) answer(f sfu.OutFrame) {
	c.mu.Lock()
	sub := c.sub
	c.mu.Unlock()
	if sub == nil {
		return
	}
	if sub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: f.SDP}) != nil {
		return
	}
	answer, err := sub.CreateAnswer(nil)
	if err != nil || sub.SetLocalDescription(answer) != nil {
		return
	}
	data, _ := json.Marshal(map[string]any{"type": sfu.FrameSubscribeAnswer, "sdp": answer.SDP})
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.WriteMessage(websocket.TextMessage, data)
}

func (c *client) candidate(f sfu.OutFrame) {
	var init *webrtc.ICECandidateInit
	if json.Unmarshal(f.Candidate, &init) != nil || init == nil {
		return
	}
	c.mu.Lock()
	pc := c.pub
	if f.PC == sfu.PCSubscribe {
		pc = c.sub
	}
	c.mu.Unlock()
	if pc != nil {
		_ = pc.AddICECandidate(*init)
	}
}

func (c *client) trickle(pc string) func(*webrtc.ICECandidate) {
	return func(cand *webrtc.ICECandidate) {
		var init any
		if cand != nil {
			init = cand.ToJSON()
		}
		data, _ := json.Marshal(map[string]any{"type": sfu.FrameCandidate, "pc": pc, "candidate": init})
		c.mu.Lock()
		defer c.mu.Unlock()
		_ = c.conn.WriteMessage(websocket.TextMessage, data)
	}
}

// sendFrames sends Opus silence, or VP8 keyframes, until the test ends.
func sendFrames(t *testing.T, track *webrtc.TrackLocalStaticSample, kind webrtc.RTPCodecType) {
	frame, every := []byte{0xf8, 0xff, 0xfe}, 20*time.Millisecond
	if kind == webrtc.RTPCodecTypeVideo {
		// A VP8 frame tag with its low bit clear starts a keyframe.
		frame, every = make([]byte, 64), 33*time.Millisecond
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	stop := time.After(30 * time.Second)
	for {
		select {
		case <-ticker.C:
			if track.WriteSample(media.Sample{Data: frame, Duration: every}) != nil {
				return
			}
		case <-stop:
			return
		case <-t.Context().Done():
			return
		}
	}
}

// layers is a video published in layers: simulcast encodings, or one
// plain track (rid ""). Each sends VP8 keyframes ending with a marker
// byte, the first letter of its rid ('v' for a plain track), so that the
// subscriber sees which layer it receives.
type layers struct {
	sender       *webrtc.RTPSender
	mid          string
	midID, ridID uint8
	tracks       map[string]*webrtc.TrackLocalStaticRTP
	paused       map[string]*atomic.Bool
	// lastSeq is the sequence number of the last packet sent by each
	// layer.
	lastSeq map[string]*atomic.Uint32
}

// pause stops or resumes the packets of a layer.
func (l *layers) pause(rid string, paused bool) {
	l.paused[rid].Store(paused)
}

// write sends a VP8 keyframe packet of a layer, ending with a marker.
func (l *layers) write(rid string, seq uint16, ts uint32, mark byte) error {
	// A VP8 payload descriptor starting partition 0, then a frame tag
	// with its low bit clear: a keyframe.
	payload := make([]byte, 64)
	payload[0] = 0x10
	payload[len(payload)-1] = mark
	pkt := &rtp.Packet{Version: 2, Marker: true, SequenceNumber: seq, Timestamp: ts, Payload: payload}
	if rid != "" {
		_ = pkt.Header.SetExtension(l.midID, []byte(l.mid))
		_ = pkt.Header.SetExtension(l.ridID, []byte(rid))
	}
	if err := l.tracks[rid].WriteRTP(pkt); err != nil {
		return err
	}
	l.lastSeq[rid].Store(uint32(seq))
	return nil
}

// marker is the last byte of a layer's payloads.
func marker(rid string) byte {
	if rid == "" {
		return 'v'
	}
	return rid[0]
}

// publishLayers opens the publish connection with a video in layers, and
// Opus silence when audio is set; they are sent until the test ends.
func (c *client) publishLayers(audio bool, rids ...string) *layers {
	c.t.Helper()
	m := &webrtc.MediaEngine{}
	require.NoError(c.t, m.RegisterDefaultCodecs())
	require.NoError(c.t, webrtc.ConfigureSimulcastExtensionHeaders(m))
	pub, err := webrtc.NewAPI(webrtc.WithMediaEngine(m)).
		NewPeerConnection(webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle})
	require.NoError(c.t, err)
	c.mu.Lock()
	c.pub = pub
	c.mu.Unlock()
	pub.OnICECandidate(c.trickle(sfu.PCPublish))
	sendonly := webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly}
	if audio {
		track, trackErr := webrtc.NewTrackLocalStaticSample(
			webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "stream")
		require.NoError(c.t, trackErr)
		_, err = pub.AddTransceiverFromTrack(track, sendonly)
		require.NoError(c.t, err)
		go sendFrames(c.t, track, webrtc.RTPCodecTypeAudio)
	}
	l := &layers{
		tracks:  map[string]*webrtc.TrackLocalStaticRTP{},
		paused:  map[string]*atomic.Bool{},
		lastSeq: map[string]*atomic.Uint32{},
	}
	tracks := make([]*webrtc.TrackLocalStaticRTP, 0, len(rids))
	for _, rid := range rids {
		var opts []func(*webrtc.TrackLocalStaticRTP)
		if rid != "" {
			opts = append(opts, webrtc.WithRTPStreamID(rid))
		}
		track, trackErr := webrtc.NewTrackLocalStaticRTP(
			webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, "video", "stream", opts...)
		require.NoError(c.t, trackErr)
		tracks = append(tracks, track)
		l.tracks[rid] = track
		l.paused[rid] = &atomic.Bool{}
		l.lastSeq[rid] = &atomic.Uint32{}
	}
	video, err := pub.AddTransceiverFromTrack(tracks[0], sendonly)
	require.NoError(c.t, err)
	for _, track := range tracks[1:] {
		require.NoError(c.t, video.Sender().AddEncoding(track))
	}
	offer, err := pub.CreateOffer(nil)
	require.NoError(c.t, err)
	require.NoError(c.t, pub.SetLocalDescription(offer))
	c.nextID++
	c.send(map[string]any{"type": sfu.FramePublishOffer, "id": c.nextID, "sdp": offer.SDP})
	f := c.expect(sfu.FramePublishAnswer)
	require.NoError(c.t, pub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: f.SDP}))

	// Simulcast packets carry their mid and rid, which the SFU reads to
	// tell the layers apart.
	l.sender, l.mid = video.Sender(), video.Mid()
	for _, ext := range l.sender.GetParameters().HeaderExtensions {
		switch ext.URI {
		case sdp.SDESMidURI:
			l.midID = uint8(ext.ID)
		case sdp.SDESRTPStreamIDURI:
			l.ridID = uint8(ext.ID)
		}
	}
	for _, rid := range rids {
		go sendLayer(c.t, l, rid)
	}
	return l
}

// sendLayer sends the VP8 keyframes of a layer until the test ends,
// skipping them while it is paused.
func sendLayer(t *testing.T, l *layers, rid string) {
	const every = 33 * time.Millisecond
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	stop := time.After(30 * time.Second)
	var ts uint32
	for {
		select {
		case <-ticker.C:
			ts += 3000
			if l.paused[rid].Load() {
				continue
			}
			if l.write(rid, uint16(l.lastSeq[rid].Load())+1, ts, marker(rid)) != nil {
				return
			}
		case <-stop:
			return
		case <-t.Context().Done():
			return
		}
	}
}

// markers reads a received video and yields the marker of each packet,
// the layer it came from.
func markers(t *testing.T, track *webrtc.TrackRemote) <-chan byte {
	out := make(chan byte, 64)
	go func() {
		for {
			pkt, _, err := track.ReadRTP()
			if err != nil || len(pkt.Payload) == 0 {
				return
			}
			select {
			case out <- pkt.Payload[len(pkt.Payload)-1]:
			case <-t.Context().Done():
				return
			}
		}
	}()
	return out
}

// waitMarker waits for a packet of a layer.
func waitMarker(t *testing.T, received <-chan byte, want byte) {
	t.Helper()
	deadline := time.After(waitFor)
	for {
		select {
		case got := <-received:
			if got == want {
				return
			}
		case <-deadline:
			require.FailNow(t, fmt.Sprintf("no packet of layer %q", want))
		}
	}
}

// noMarker checks that no packet of a layer comes for a while.
func noMarker(t *testing.T, received <-chan byte, unwanted byte, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case got := <-received:
			require.NotEqual(t, unwanted, got, "packet of layer %q", unwanted)
		case <-deadline:
			return
		}
	}
}
