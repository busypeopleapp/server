package call

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call/internal/timeline"
	"busypeople.tech/server/pkg/integration/internal/connect"
)

// The media server's protocol (cmd/sfu/README.md), as a bot uses it.
const (
	subprotocol = "busypeople-sfu.v1"

	frameJoin            = "join"
	frameJoined          = "joined"
	frameSubscribeOffer  = "subscribe_offer"
	frameSubscribeAnswer = "subscribe_answer"
	frameCandidate       = "candidate"
	frameRefresh         = "refresh"
	framePing            = "ping"
	frameError           = "error"
	pcSubscribe          = "subscribe"

	closeRemoved   = 4403
	closeReplaced  = 4409
	closeCallEnded = 4410
)

// Timings of a connection to the media server.
const (
	handshakeTimeout = 15 * time.Second
	writeTimeout     = 10 * time.Second
	// pingPeriod is how often the server is pinged, and readTimeout how
	// long it may stay silent.
	pingPeriod  = 10 * time.Second
	readTimeout = 30 * time.Second
	// failedAfter is how long the media may stay cut, which the server
	// tries to repair, before joining again.
	failedAfter = 5 * time.Second
	// renewBefore is how long before its end the access is renewed, or
	// half of what is left when shorter; renewRetry when it failed.
	renewBefore = 5 * time.Minute
	renewRetry  = 20 * time.Second
	// renewFloor is the least between two renewals, whatever the clocks of
	// the bot and the server say.
	renewFloor = 30 * time.Second
	// maxFrame is the largest frame read.
	maxFrame = 1 << 20
	// opusPayloadType is only a default: the server's offer tells its own.
	opusPayloadType = 111
)

// connection is a connection to the media server: a socket, and a peer
// connection which receives the audio.
type connection struct {
	call *Call
	ctx  context.Context //nolint:containedctx // the connection's own life
	ws   *websocket.Conn
	pc   *webrtc.PeerConnection
	wmtx sync.Mutex
	// waiting are the candidates received before the first offer.
	waiting []webrtc.ICECandidateInit
	wg      sync.WaitGroup
	// guard checks the addresses of the audio, nil without a check.
	guard *guard
	// connected tells the audio was connected once; blocked, that it could
	// not be, and that addresses were refused.
	connected, blocked atomic.Bool
}

// inFrame is a frame the server sends.
type inFrame struct {
	Type      string          `json:"type"`
	SDP       string          `json:"sdp"`
	PC        string          `json:"pc"`
	Candidate json.RawMessage `json:"candidate"`
	Code      string          `json:"code"`
	Message   string          `json:"message"`
}

// outFrame is a frame the bot sends.
type outFrame struct {
	Type  string `json:"type"`
	ID    int64  `json:"id,omitempty"`
	Token string `json:"token,omitempty"`
	SDP   string `json:"sdp,omitempty"`
}

// candidateFrame carries a candidate of the bot; null once it has no more.
type candidateFrame struct {
	Type      string                   `json:"type"`
	PC        string                   `json:"pc"`
	Candidate *webrtc.ICECandidateInit `json:"candidate"`
}

// connect connects to the media server and receives the audio until the
// connection is lost, or the call is over: it then stops the call.
func (c *Call) connect(access *integration.CallAccess) error {
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	ws, err := dial(ctx, c.client, access.SFU.URL)
	if err != nil {
		return err
	}
	defer func() { _ = ws.Close() }()
	guard, err := newGuard(c.client.AddressCheck())
	if err != nil {
		return err
	}
	pc, err := newPeerConnection(access.ICEServers, guard)
	if err != nil {
		return err
	}
	conn := &connection{call: c, ctx: ctx, ws: ws, pc: pc, guard: guard}
	conn.listen()
	conn.wg.Go(func() { conn.ping() })
	conn.wg.Go(func() { conn.renew(access.SFU.ExpiresAt) })
	err = conn.send(outFrame{Type: frameJoin, ID: 1, Token: access.SFU.Token})
	if err == nil {
		err = conn.read()
	}
	cancel()
	_ = pc.Close()
	conn.wg.Wait()
	if closed, ok := errors.AsType[*websocket.CloseError](err); ok {
		switch closed.Code {
		case closeCallEnded:
			c.stop(errStopped)
		case closeRemoved:
			c.stop(ErrRemoved)
		case closeReplaced:
			c.stop(ErrReplaced)
		}
	}
	return conn.lost(err)
}

// dial opens the socket, with the TLS configuration and the address check of
// the client.
func dial(ctx context.Context, client *integration.Client, url string) (*websocket.Conn, error) {
	d := connect.WebSocket(client.HTTPClient(), client.AddressCheck(), handshakeTimeout, subprotocol)
	ws, resp, err := d.DialContext(ctx, url, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to reach the media server: %w", err)
	}
	ws.SetReadLimit(maxFrame)
	return ws, nil
}

// newPeerConnection creates a connection that takes Opus only, to the
// addresses guard accepts when not nil.
func newPeerConnection(servers []integration.CallICEServer, guard *guard) (*webrtc.PeerConnection, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		MimeType: webrtc.MimeTypeOpus, ClockRate: timeline.Rate, Channels: 2,
		SDPFmtpLine: "minptime=10;useinbandfec=1;usedtx=1", PayloadType: opusPayloadType,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, fmt.Errorf("failed to register Opus: %w", err)
	}
	registry := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, registry); err != nil {
		return nil, fmt.Errorf("failed to register the interceptors: %w", err)
	}
	config := webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle}
	for _, s := range servers {
		ice := webrtc.ICEServer{URLs: s.URLs, Username: s.Username}
		if s.Credential != "" {
			ice.Credential = s.Credential
		}
		config.ICEServers = append(config.ICEServers, ice)
	}
	settings := webrtc.SettingEngine{}
	if guard != nil {
		guard.set(&settings)
	}
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(registry),
		webrtc.WithSettingEngine(settings)).NewPeerConnection(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create the peer connection: %w", err)
	}
	return pc, nil
}

// listen takes what the peer connection tells.
func (n *connection) listen() {
	n.pc.OnICECandidate(func(cand *webrtc.ICECandidate) {
		f := candidateFrame{Type: frameCandidate, PC: pcSubscribe}
		if cand != nil {
			f.Candidate = new(cand.ToJSON())
		}
		_ = n.send(f)
	})
	n.pc.OnTrack(func(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { n.receive(t) })
	n.pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateConnected {
			n.connected.Store(true)
		}
		if s != webrtc.PeerConnectionStateFailed {
			return
		}
		if !n.connected.Load() && n.guard.refusal() != nil {
			n.blocked.Store(true)
			_ = n.ws.Close()
			return
		}
		time.AfterFunc(failedAfter, func() {
			if n.pc.ConnectionState() == webrtc.PeerConnectionStateFailed {
				_ = n.ws.Close()
			}
		})
	})
}

// lost is why the connection was lost: err, or the address refused once it
// is no use joining again. A server may well give addresses that are refused
// next to one that works, so a refusal alone tells nothing: the bot gives up
// when the audio never connected, or no longer does.
func (n *connection) lost(err error) error {
	c := n.call
	switch {
	case n.connected.Load():
		c.reached, c.blocked = true, 0
	case n.blocked.Load():
		c.blocked++
		if !c.reached || c.blocked >= joinTries {
			return fmt.Errorf("failed to connect the audio to the media server: %w", n.guard.refusal())
		}
	}
	return err
}

// receive puts a track on its speaker's timeline, until it ends. The
// server names the stream "user/device".
func (n *connection) receive(t *webrtc.TrackRemote) {
	user, device, ok := strings.Cut(t.StreamID(), "/")
	if !ok || t.Kind() != webrtc.RTPCodecTypeAudio {
		return
	}
	line, isNew := n.call.timelineOf(user, device)
	if isNew {
		// Apart: naming them may call the API, and the audio does not wait.
		go n.call.addSpeaker(user, device, line)
	}
	track := line.Track()
	for {
		p, _, err := t.ReadRTP()
		if err != nil {
			return
		}
		track.Push(p.SequenceNumber, p.Timestamp, bytes.Clone(p.Payload))
	}
}

// read reads the server's frames until the socket closes.
func (n *connection) read() error {
	for {
		_ = n.ws.SetReadDeadline(time.Now().Add(readTimeout))
		_, data, err := n.ws.ReadMessage()
		if err != nil {
			return fmt.Errorf("lost the media server: %w", err)
		}
		var f inFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		switch f.Type {
		case frameJoined:
			n.call.log.InfoContext(n.ctx, "in the call")
		case frameSubscribeOffer:
			if err = n.answer(f.SDP); err != nil {
				return err
			}
		case frameCandidate:
			n.candidate(f)
		case frameError:
			n.call.log.WarnContext(n.ctx, "the media server refused a request",
				slog.String("code", f.Code), slog.String("message", f.Message))
		}
	}
}

// answer answers the server's offer: whose audio it forwards changed, or
// it repairs the connection.
func (n *connection) answer(sdp string) error {
	if err := n.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		return fmt.Errorf("failed to read the media server's offer: %w", err)
	}
	for _, c := range n.waiting {
		_ = n.pc.AddICECandidate(c)
	}
	n.waiting = nil
	answer, err := n.pc.CreateAnswer(nil)
	if err != nil {
		return fmt.Errorf("failed to answer the media server: %w", err)
	}
	if err = n.pc.SetLocalDescription(answer); err != nil {
		return fmt.Errorf("failed to answer the media server: %w", err)
	}
	return n.send(outFrame{Type: frameSubscribeAnswer, SDP: answer.SDP})
}

// candidate adds a candidate of the server.
func (n *connection) candidate(f inFrame) {
	var c *webrtc.ICECandidateInit
	if json.Unmarshal(f.Candidate, &c) != nil || c == nil || f.PC != pcSubscribe {
		return
	}
	if n.pc.RemoteDescription() == nil {
		n.waiting = append(n.waiting, *c)
		return
	}
	if err := n.pc.AddICECandidate(*c); err != nil {
		n.call.log.DebugContext(n.ctx, "invalid ICE candidate", slog.Any("error", err))
	}
}

// ping pings the server, and closes the socket when the call stops.
func (n *connection) ping() {
	t := time.NewTicker(pingPeriod)
	defer t.Stop()
	for id := int64(2); ; id++ {
		select {
		case <-n.ctx.Done():
			_ = n.ws.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseGoingAway, ""), time.Now().Add(time.Second))
			_ = n.ws.Close()
			return
		case <-t.C:
			_ = n.send(outFrame{Type: framePing, ID: id})
		}
	}
}

// renew renews the access before it ends. When it cannot, the server
// closes the socket at the end of the access, and the bot joins again.
func (n *connection) renew(expiresAt time.Time) {
	for floor := time.Duration(0); ; floor = renewFloor {
		left := time.Until(expiresAt)
		wait := max(left-min(renewBefore, left/2), floor)
		for {
			if sleep(n.ctx, wait) != nil {
				return
			}
			access, err := n.call.client.JoinCall(n.ctx, n.call.id, integration.CallJoin{Device: n.call.opts.Device})
			if err == nil {
				err = n.send(outFrame{Type: frameRefresh, Token: access.SFU.Token})
				expiresAt = access.SFU.ExpiresAt
			}
			if err == nil {
				break
			}
			if n.ctx.Err() == nil {
				n.call.log.WarnContext(n.ctx, "failed to renew the access to the call", slog.Any("error", err))
			}
			if !temporary(err) {
				return
			}
			wait = renewRetry
		}
	}
}

// send sends a frame.
func (n *connection) send(f any) error {
	n.wmtx.Lock()
	defer n.wmtx.Unlock()
	_ = n.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	if err := n.ws.WriteJSON(f); err != nil {
		return fmt.Errorf("failed to write to the media server: %w", err)
	}
	return nil
}
