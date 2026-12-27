// Package calltest is the media server of the fake server's calls
// (integrationtest): it sends real audio over WebRTC to the bots of
// integrations under test, from the machine's own addresses (its WebSocket is
// on the loopback one). It compiles a WebRTC library: import it only to test a
// bot that listens to calls.
//
//	fake := integrationtest.NewServer()
//	media := calltest.NewServer(fake)
//	presence, _ := fake.InviteToCall(installation, alice, nil)
//	voice := media.Speak(presence, alice, "laptop")
//	fake.AnswerCall(presence, alice, "accepted")
//	voice.Play(frames...)
package calltest

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"busypeople.tech/server/pkg/integration/integrationtest"
)

const (
	// TokenLifetime is how long the accesses last, as the server's.
	TokenLifetime = time.Hour
	// FrameDuration is the length of the frames [Voice.Play] sends.
	FrameDuration = 20 * time.Millisecond

	clockRate    = 48000
	frameSamples = clockRate / 50
)

// Server is a fake media server.
type Server struct {
	http *httptest.Server

	mtx      sync.Mutex
	lifetime time.Duration
	// tokens are the presence and device of each token given.
	tokens    map[string]grant
	calls     map[string]*room
	refreshed int
	// candidates are given to the bots besides the server's own.
	candidates []string
}

// Voice is someone speaking in a call, from a device.
type Voice struct {
	server *Server
	key    string
	user   string
	track  *webrtc.TrackLocalStaticRTP

	mtx sync.Mutex
	seq uint16
	ts  uint32
}

// grant is what a token lets in.
type grant struct {
	presence, device string
	expiresAt        time.Time
}

// room is a bot's call.
type room struct {
	allowed map[string]bool
	voices  map[string]*Voice
	session *session
}

// NewServer starts a media server for the calls of fake;
// [Server.Shutdown] stops it.
func NewServer(fake *integrationtest.Server) *Server {
	s := &Server{lifetime: TokenLifetime, tokens: map[string]grant{}, calls: map[string]*room{}}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	fake.SetCallMedia(s)
	return s
}

// Shutdown stops the server.
func (s *Server) Shutdown() {
	s.mtx.Lock()
	var sessions []*session
	for _, r := range s.calls {
		if r.session != nil {
			sessions = append(sessions, r.session)
		}
	}
	s.mtx.Unlock()
	for _, sess := range sessions {
		sess.drop()
	}
	s.http.Close()
}

// SetTokenLifetime sets how long the next accesses last.
func (s *Server) SetTokenLifetime(d time.Duration) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.lifetime = d
}

// SetCandidates sets ICE candidates given to the next bots that connect,
// besides the server's own: addresses that lead elsewhere, such as
// "candidate:1 1 udp 2130706431 192.0.2.1 3478 typ host".
func (s *Server) SetCandidates(candidates ...string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.candidates = candidates
}

// Refreshed is how many accesses the bots renewed without reconnecting.
func (s *Server) Refreshed() int {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.refreshed
}

// Connected tells a bot is connected to a call.
func (s *Server) Connected(presence string) bool {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.room(presence).session != nil
}

// Drop cuts a bot's connection without a word, as a lost network does.
func (s *Server) Drop(presence string) {
	s.mtx.Lock()
	sess := s.room(presence).session
	s.mtx.Unlock()
	if sess != nil {
		sess.drop()
	}
}

// Speak makes someone take part in a call from a device. The bot gets
// their audio once they accept ([integrationtest.Server.AnswerCall]).
func (s *Server) Speak(presence, user, device string) *Voice {
	key := user + "/" + device
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeOpus, ClockRate: clockRate, Channels: 2,
	}, "audio", key)
	if err != nil {
		panic(err) // The capability is ours: it cannot fail.
	}
	v := &Voice{server: s, key: key, user: user, track: track}
	var b [6]byte
	_, _ = rand.Read(b[:])
	v.seq = uint16(b[0])<<8 | uint16(b[1])
	v.ts = uint32(b[2])<<24 | uint32(b[3])<<16 | uint32(b[4])<<8 | uint32(b[5])
	s.mtx.Lock()
	r := s.room(presence)
	r.voices[key] = v
	sess := r.session
	s.mtx.Unlock()
	if sess != nil {
		sess.negotiate()
	}
	return v
}

// Play sends Opus packets of 20 ms, at the pace of speech.
func (v *Voice) Play(frames ...[]byte) {
	t := time.NewTicker(FrameDuration)
	defer t.Stop()
	for _, f := range frames {
		v.Send(f)
		<-t.C
	}
}

// Send sends an Opus packet of 20 ms now.
func (v *Voice) Send(opus []byte) {
	v.mtx.Lock()
	defer v.mtx.Unlock()
	_ = v.track.WriteRTP(&rtp.Packet{
		Version: 2, SequenceNumber: v.seq, Timestamp: v.ts, Payload: opus,
	})
	v.seq++
	v.ts += frameSamples
}

// Pause lets time go by without a packet, as a device does in silence.
func (v *Voice) Pause(d time.Duration) {
	time.Sleep(d)
	v.mtx.Lock()
	defer v.mtx.Unlock()
	v.ts += uint32(d * clockRate / time.Second)
}

// Lose skips packets, as a bad network does.
func (v *Voice) Lose(packets int) {
	v.mtx.Lock()
	v.seq += uint16(packets)
	v.mtx.Unlock()
	v.Pause(time.Duration(packets) * FrameDuration)
}

// Leave takes the person out of the call.
func (v *Voice) Leave() {
	v.server.mtx.Lock()
	var sess *session
	for _, r := range v.server.calls {
		if r.voices[v.key] == v {
			delete(r.voices, v.key)
			sess = r.session
		}
	}
	v.server.mtx.Unlock()
	if sess != nil {
		sess.negotiate()
	}
}

// Access gives a bot's access to a call ([integrationtest.CallMedia]).
func (s *Server) Access(presence, device string) (string, string, time.Time) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	token, expiresAt := rand.Text(), time.Now().Add(s.lifetime)
	s.tokens[token] = grant{presence: presence, device: device, expiresAt: expiresAt}
	return "ws" + strings.TrimPrefix(s.http.URL, "http"), token, expiresAt
}

// Allow tells whether a bot gets the audio of someone
// ([integrationtest.CallMedia]).
func (s *Server) Allow(presence, user string, allowed bool) {
	s.mtx.Lock()
	r := s.room(presence)
	r.allowed[user] = allowed
	sess := r.session
	s.mtx.Unlock()
	if sess != nil {
		sess.negotiate()
	}
}

// Close closes a bot's connection ([integrationtest.CallMedia]).
func (s *Server) Close(presence string, code int, reason string) {
	s.mtx.Lock()
	sess := s.room(presence).session
	s.mtx.Unlock()
	if sess != nil {
		sess.close(code, reason)
	}
}

// room is the call of a presence; the lock is held.
func (s *Server) room(presence string) *room {
	r := s.calls[presence]
	if r == nil {
		r = &room{allowed: map[string]bool{}, voices: map[string]*Voice{}}
		s.calls[presence] = r
	}
	return r
}

// heard are the voices a bot gets, by user/device.
func (s *Server) heard(presence string) map[string]*Voice {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	r := s.room(presence)
	out := map[string]*Voice{}
	for key, v := range r.voices {
		if r.allowed[v.user] {
			out[key] = v
		}
	}
	return out
}

// check is what a token lets in; false when it is unknown or over.
func (s *Server) check(token string) (grant, bool) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	g, ok := s.tokens[token]
	return g, ok && time.Now().Before(g.expiresAt)
}

// serve serves a bot's socket.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{
		Subprotocols: []string{"busypeople-sfu.v1"}, CheckOrigin: func(*http.Request) bool { return true },
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	sess := &session{server: s, ws: ws, senders: map[string]*webrtc.RTPSender{}}
	sess.run()
}
