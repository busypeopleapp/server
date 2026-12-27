package calltest

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

// The close codes the server uses by itself.
const (
	closeBadRequest   = 4400
	closeUnauthorized = 4401
	closeReplaced     = 4409
)

// session is a bot's connection.
type session struct {
	server *Server
	ws     *websocket.Conn
	grant  grant
	pc     *webrtc.PeerConnection

	wmtx sync.Mutex

	mtx sync.Mutex
	// senders send the voices, by user/device.
	senders map[string]*webrtc.RTPSender
	// offering tells an offer waits for its answer; dirty, that another
	// must follow.
	offering, dirty bool
	waiting         []webrtc.ICECandidateInit
	expiry          *time.Timer
}

// frame is a frame, both ways.
type frame struct {
	Type      string                   `json:"type"`
	ID        *int64                   `json:"id,omitempty"`
	Re        *int64                   `json:"re,omitempty"`
	Token     string                   `json:"token,omitempty"`
	SDP       string                   `json:"sdp,omitempty"`
	PC        string                   `json:"pc,omitempty"`
	Candidate *webrtc.ICECandidateInit `json:"candidate,omitempty"`
	Code      string                   `json:"code,omitempty"`
}

// run serves the bot until its socket closes.
func (n *session) run() {
	defer func() { _ = n.ws.Close() }()
	var f frame
	if n.ws.ReadJSON(&f) != nil || f.Type != "join" {
		n.close(closeBadRequest, "join first")
		return
	}
	var ok bool
	if n.grant, ok = n.server.check(f.Token); !ok {
		n.close(closeUnauthorized, "invalid token")
		return
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{BundlePolicy: webrtc.BundlePolicyMaxBundle})
	if err != nil {
		n.close(websocket.CloseInternalServerErr, err.Error())
		return
	}
	defer func() { _ = pc.Close() }()
	n.pc = pc
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			n.send(frame{Type: "candidate", PC: "subscribe", Candidate: new(c.ToJSON())})
		}
	})
	n.expireAt(n.grant.expiresAt)
	defer func() { n.expiry.Stop() }()

	n.server.mtx.Lock()
	r := n.server.room(n.grant.presence)
	old := r.session
	r.session = n
	candidates := n.server.candidates
	n.server.mtx.Unlock()
	if old != nil {
		old.close(closeReplaced, "replaced")
	}
	defer func() {
		n.server.mtx.Lock()
		if r.session == n {
			r.session = nil
		}
		n.server.mtx.Unlock()
	}()
	n.send(map[string]any{"type": "joined", "re": f.ID, "session": n.grant.device, "participants": []any{}})
	for _, c := range candidates {
		n.send(frame{Type: "candidate", PC: "subscribe", Candidate: &webrtc.ICECandidateInit{Candidate: c}})
	}
	n.negotiate()
	n.read()
}

// read reads the bot's frames.
func (n *session) read() {
	for {
		var f frame
		if err := n.ws.ReadJSON(&f); err != nil {
			if _, bad := errors.AsType[*json.SyntaxError](err); bad {
				n.close(closeBadRequest, "not JSON")
			}
			return
		}
		switch f.Type {
		case "ping":
			n.send(frame{Type: "pong", Re: f.ID})
		case "candidate":
			n.candidate(f.Candidate)
		case "subscribe_answer":
			n.answered(f.SDP)
		case "refresh":
			g, ok := n.server.check(f.Token)
			if !ok || g.presence != n.grant.presence || g.device != n.grant.device {
				n.close(closeUnauthorized, "invalid token")
				return
			}
			n.server.mtx.Lock()
			n.server.refreshed++
			n.server.mtx.Unlock()
			n.expireAt(g.expiresAt)
		case "leave":
			n.close(websocket.CloseNormalClosure, "")
			return
		}
	}
}

// negotiate offers the voices the bot gets, when they changed.
func (n *session) negotiate() {
	n.mtx.Lock()
	defer n.mtx.Unlock()
	n.offer()
}

// offer makes the offer; the lock is held.
func (n *session) offer() {
	if n.pc == nil {
		return
	}
	if n.offering {
		n.dirty = true
		return
	}
	voices, changed := n.server.heard(n.grant.presence), false
	for key, sender := range n.senders {
		if v := voices[key]; v == nil || sender.Track() != v.track {
			_ = n.pc.RemoveTrack(sender)
			delete(n.senders, key)
			changed = true
		}
	}
	for key, v := range voices {
		if n.senders[key] != nil {
			continue
		}
		sender, err := n.pc.AddTrack(v.track)
		if err != nil {
			continue
		}
		n.senders[key] = sender
		changed = true
	}
	n.dirty = false
	if !changed {
		return
	}
	offer, err := n.pc.CreateOffer(nil)
	if err != nil || n.pc.SetLocalDescription(offer) != nil {
		return
	}
	n.offering = true
	n.send(frame{Type: "subscribe_offer", SDP: offer.SDP})
}

// answered applies the bot's answer, then offers what changed meanwhile.
func (n *session) answered(sdp string) {
	n.mtx.Lock()
	defer n.mtx.Unlock()
	if !n.offering || n.pc.SetRemoteDescription(
		webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}) != nil {
		n.send(frame{Type: "error", Code: "bad_sdp"})
		return
	}
	n.offering = false
	for _, c := range n.waiting {
		_ = n.pc.AddICECandidate(c)
	}
	n.waiting = nil
	if n.dirty {
		n.offer()
	}
}

// candidate adds a candidate of the bot.
func (n *session) candidate(c *webrtc.ICECandidateInit) {
	if c == nil {
		return
	}
	n.mtx.Lock()
	defer n.mtx.Unlock()
	if n.pc.RemoteDescription() == nil {
		n.waiting = append(n.waiting, *c)
		return
	}
	_ = n.pc.AddICECandidate(*c)
}

// expireAt closes the connection at the end of its access.
func (n *session) expireAt(at time.Time) {
	n.mtx.Lock()
	defer n.mtx.Unlock()
	if n.expiry != nil {
		n.expiry.Stop()
	}
	n.expiry = time.AfterFunc(time.Until(at), func() { n.close(closeUnauthorized, "token expired") })
}

// send sends a frame.
func (n *session) send(f any) {
	n.wmtx.Lock()
	defer n.wmtx.Unlock()
	_ = n.ws.WriteJSON(f)
}

// close closes the socket with a code.
func (n *session) close(code int, reason string) {
	_ = n.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason),
		time.Now().Add(time.Second))
	_ = n.ws.Close()
}

// drop cuts the socket without a word.
func (n *session) drop() {
	_ = n.ws.Close()
}
