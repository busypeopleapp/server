package sfu

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

// participant is a device in a room. It outlives its sessions: its tracks
// stay forwarded while it reconnects. All of it belongs to the room loop.
type participant struct {
	room   *room
	key    string
	user   types.IDV7
	device string
	// guest tells the user is a guest, from outside the workspace.
	guest bool
	// bot is the presence of a bot; none for a person.
	bot types.IDV7
	// issuedAt is when the room token of a guest was signed.
	issuedAt int64
	// keyID is the key that signed the room token.
	keyID string
	kind  string

	sess  *session
	gen   int
	grace *time.Timer

	pub, sub *webrtc.PeerConnection
	// mids maps the active sections of the last publish offer to sources.
	mids    map[string]string
	sources map[string]*source
	muted   map[string]bool
	// layers are the qualities asked for, by publishing device.
	layers map[string]string
	// downs are the tracks forwarded to this device, by publishing device
	// and source.
	downs   map[string]*downTrack
	pending map[string][]webrtc.ICECandidateInit

	subOffering bool
	subDirty    bool
	subRestart  bool
	subState    webrtc.ICEConnectionState
	subTimer    *time.Timer
}

func newParticipant(r *room, c roomtoken.Claims) *participant {
	return &participant{
		room:    r,
		key:     deviceKey(c.User.String(), c.Device),
		user:    c.User,
		device:  c.Device,
		guest:   c.Guest,
		bot:     c.Bot,
		sources: map[string]*source{},
		muted:   map[string]bool{},
		layers:  map[string]string{},
		downs:   map[string]*downTrack{},
		pending: map[string][]webrtc.ICECandidateInit{},
	}
}

// takeOver ends the device's previous session and connections, keeping
// its sources: the others keep their frozen frame until it publishes
// again.
func (p *participant) takeOver() {
	if p.sess != nil {
		p.sess.close(CloseReplaced, "replaced by a newer session")
		p.sess = nil
	}
	if p.grace != nil {
		p.grace.Stop()
		p.grace = nil
	}
	p.closePeers()
	gen := p.gen + 1
	time.AfterFunc(p.room.instance.cfg.Timings.Grace, func() {
		p.room.do(func() {
			if p.gen == gen {
				p.dropSilentSources()
			}
		})
	})
}

// connect opens the session's peer connections, and offers it the others'
// tracks. A bot only receives.
func (p *participant) connect(s *session) error {
	gen := p.gen
	sub, err := p.room.instance.newPeerConnection(s.ice)
	if err != nil {
		return err
	}
	var pub *webrtc.PeerConnection
	if p.bot.Zero() {
		if pub, err = p.room.instance.newPeerConnection(s.ice); err != nil {
			_ = sub.Close()
			return err
		}
		pub.OnTrack(func(t *webrtc.TrackRemote, recv *webrtc.RTPReceiver) {
			p.room.do(func() {
				if p.gen == gen && p.pub == pub {
					p.onTrack(t, recv)
				}
			})
		})
		pub.OnICECandidate(candidateSender(s, PCPublish))
	}
	sub.OnICECandidate(candidateSender(s, PCSubscribe))
	sub.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		p.room.do(func() {
			if p.gen == gen {
				p.subICE(state)
			}
		})
	})
	p.pub, p.sub = pub, sub
	for _, q := range p.room.parts {
		if q != p {
			for _, src := range q.sources {
				p.subscribe(src)
			}
		}
	}
	p.negotiate()
	return nil
}

// closePeers closes the peer connections and the tracks forwarded to them.
func (p *participant) closePeers() {
	for k, d := range p.downs {
		d.stop()
		d.src.detach(d)
		delete(p.downs, k)
	}
	pub, sub := p.pub, p.sub
	p.pub, p.sub = nil, nil
	p.pending = map[string][]webrtc.ICECandidateInit{}
	p.subOffering, p.subDirty, p.subRestart = false, false, false
	if p.subTimer != nil {
		p.subTimer.Stop()
		p.subTimer = nil
	}
	go func() {
		for _, pc := range []*webrtc.PeerConnection{pub, sub} {
			if pc != nil {
				_ = pc.Close()
			}
		}
	}()
}

// publishOffer answers the browser's offer of its tracks.
func (p *participant) publishOffer(f InFrame) {
	if p.pub == nil {
		return
	}
	desc := &sdp.SessionDescription{}
	if err := desc.UnmarshalString(f.SDP); err != nil {
		p.sess.fail(f, ErrorBadSDP, "the offer is not valid SDP")
		return
	}
	mids, ok := sourcesOf(desc, p.kind)
	if !ok {
		p.sess.fail(f, ErrorKindNotAllowed, "an audio call has no video")
		return
	}
	if err := p.pub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: f.SDP}); err != nil {
		p.sess.fail(f, ErrorBadSDP, err.Error())
		return
	}
	answer, err := p.pub.CreateAnswer(nil)
	if err == nil {
		err = p.pub.SetLocalDescription(answer)
	}
	if err != nil {
		p.sess.fail(f, ErrorBadSDP, err.Error())
		return
	}
	p.mids = mids
	p.flushCandidates(PCPublish)
	p.sess.send(OutFrame{Type: FramePublishAnswer, Re: f.ID, SDP: answer.SDP})
	for name := range p.sources {
		if !hasValue(mids, name) {
			p.dropSource(name)
		}
	}
}

// onTrack starts forwarding a track (or a simulcast layer) the device
// publishes.
func (p *participant) onTrack(t *webrtc.TrackRemote, recv *webrtc.RTPReceiver) {
	name := ""
	var mid string
	for _, tr := range p.pub.GetTransceivers() {
		if tr.Receiver() == recv {
			mid = tr.Mid()
			name = p.mids[mid]
		}
	}
	if name == "" {
		return
	}
	codec := t.Codec().RTPCodecCapability
	src := p.sources[name]
	if src != nil && src.codec.MimeType != codec.MimeType {
		p.dropSource(name)
		src = nil
	}
	fresh := src == nil
	if fresh {
		src = newSource(p, name, t.Kind(), codec)
		p.sources[name] = src
		MediaTracks.Inc(name)
	}
	l := src.addLayer(t, recv, p.pub)
	go l.read()
	if !fresh {
		src.refreshWants()
		return
	}
	if name == SourceScreen && !p.muted[SourceScreen] {
		p.takeScreen()
	}
	p.room.broadcast(p, OutFrame{Type: FrameTracks, User: p.user, Device: p.device, Tracks: p.tracks()})
	for _, q := range p.room.parts {
		if q != p {
			q.subscribe(src)
			q.negotiate()
		}
	}
}

// takeScreen makes this device the only one sharing its screen: another
// device sharing has its screen muted, and is told to stop with a
// screen_taken frame; the others get its muted frame.
func (p *participant) takeScreen() {
	for _, q := range p.room.parts {
		if q == p || q.sources[SourceScreen] == nil || q.muted[SourceScreen] {
			continue
		}
		q.muted[SourceScreen] = true
		if q.sess != nil {
			q.sess.send(OutFrame{Type: FrameScreenTaken, User: p.user, Device: p.device})
		}
		p.room.broadcast(
			q,
			OutFrame{Type: FrameMuted, User: q.user, Device: q.device, Source: SourceScreen, Muted: new(true)},
		)
	}
}

// dropSource stops forwarding a source: the others renegotiate without it.
func (p *participant) dropSource(name string) {
	src := p.sources[name]
	if src == nil {
		return
	}
	delete(p.sources, name)
	src.flushBytes()
	MediaTracks.Dec(name)
	p.room.broadcast(p, OutFrame{Type: FrameTracks, User: p.user, Device: p.device, Tracks: p.tracks()})
	for _, q := range p.room.parts {
		if q != p {
			q.unsubscribe(src)
			q.negotiate()
		}
	}
}

// dropSilentSources drops the sources a device that came back no longer
// publishes.
func (p *participant) dropSilentSources() {
	for name, src := range p.sources {
		if !src.live() {
			p.dropSource(name)
		}
	}
}

// subscribe forwards a source to this device, if it may have it.
func (p *participant) subscribe(src *source) {
	key := src.owner.key + " " + src.name
	if p.sub == nil || p.downs[key] != nil || !p.takes(src) {
		return
	}
	local, err := webrtc.NewTrackLocalStaticRTP(src.codec, src.name, src.owner.key)
	if err != nil {
		p.room.instance.logger.Error("failed to create a forwarded track", zap.Error(err))
		return
	}
	sender, err := p.sub.AddTrack(local)
	if err != nil {
		p.room.instance.logger.Error("failed to add a forwarded track", zap.Error(err))
		return
	}
	d := newDownTrack(src, local, sender, p.quality(src.owner.key))
	d.strict = !p.bot.Zero()
	p.downs[key] = d
	src.attach(d)
	go d.readRTCP()
}

// unsubscribe stops forwarding a source to this device.
func (p *participant) unsubscribe(src *source) {
	key := src.owner.key + " " + src.name
	d := p.downs[key]
	if d == nil {
		return
	}
	delete(p.downs, key)
	d.stop()
	d.flushBytes()
	src.detach(d)
	if p.sub != nil {
		if err := p.sub.RemoveTrack(d.sender); err != nil {
			p.room.instance.logger.Debug("failed to remove a forwarded track", zap.Error(err))
		}
	}
}

// negotiate offers the subscribe connection's changes, one offer at a time.
func (p *participant) negotiate() {
	if p.sub == nil || p.sess == nil || len(p.sub.GetTransceivers()) == 0 {
		return
	}
	if p.subOffering {
		p.subDirty = true
		return
	}
	offer, err := p.sub.CreateOffer(&webrtc.OfferOptions{ICERestart: p.subRestart})
	if err == nil {
		err = p.sub.SetLocalDescription(offer)
	}
	if err != nil {
		p.room.instance.logger.Error("failed to offer the subscribe connection", zap.Error(err))
		return
	}
	p.subOffering, p.subDirty, p.subRestart = true, false, false
	p.sess.send(OutFrame{Type: FrameSubscribeOffer, SDP: offer.SDP})
}

// subscribeAnswer applies the browser's answer to the last subscribe
// offer, then offers what changed meanwhile.
func (p *participant) subscribeAnswer(f InFrame) {
	if !p.subOffering {
		p.sess.fail(f, ErrorBadSDP, "no subscribe offer is waiting for an answer")
		return
	}
	err := p.sub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: f.SDP})
	p.subOffering = false
	if err != nil {
		_ = p.sub.SetLocalDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeRollback})
		p.subDirty = true
		p.sess.fail(f, ErrorBadSDP, err.Error())
		return
	}
	p.flushCandidates(PCSubscribe)
	if p.subDirty {
		p.negotiate()
	}
}

// candidate adds a browser's ICE candidate, once its connection has the
// remote description.
func (p *participant) candidate(f InFrame) {
	if f.Candidate == nil {
		return
	}
	pc := p.peer(f.PC)
	if pc == nil {
		return
	}
	if pc.RemoteDescription() == nil {
		p.pending[f.PC] = append(p.pending[f.PC], *f.Candidate)
		return
	}
	if err := pc.AddICECandidate(*f.Candidate); err != nil {
		p.room.instance.logger.Debug("invalid ICE candidate", zap.Error(err))
	}
}

func (p *participant) flushCandidates(name string) {
	pc := p.peer(name)
	for _, c := range p.pending[name] {
		if err := pc.AddICECandidate(c); err != nil {
			p.room.instance.logger.Debug("invalid ICE candidate", zap.Error(err))
		}
	}
	delete(p.pending, name)
}

func (p *participant) peer(name string) *webrtc.PeerConnection {
	switch name {
	case PCPublish:
		return p.pub
	case PCSubscribe:
		return p.sub
	}
	return nil
}

// subICE restarts ICE on a subscribe connection that stays disconnected,
// or failed.
func (p *participant) subICE(state webrtc.ICEConnectionState) {
	p.subState = state
	//nolint:exhaustive // the other states change nothing
	switch state {
	case webrtc.ICEConnectionStateDisconnected:
		if p.subTimer != nil {
			return
		}
		gen := p.gen
		p.subTimer = time.AfterFunc(p.room.instance.cfg.Timings.ICERestart, func() {
			p.room.do(func() {
				p.subTimer = nil
				if p.gen == gen && p.subState == webrtc.ICEConnectionStateDisconnected {
					p.restartICE()
				}
			})
		})
	case webrtc.ICEConnectionStateFailed:
		p.restartICE()
	case webrtc.ICEConnectionStateConnected, webrtc.ICEConnectionStateCompleted:
		if p.subTimer != nil {
			p.subTimer.Stop()
			p.subTimer = nil
		}
	}
}

func (p *participant) restartICE() {
	p.subRestart = true
	if p.subOffering {
		p.subDirty = true
		return
	}
	p.negotiate()
}

// mute tells the others a source of this device turned off or on. A
// screen turned on takes over the one another device shares.
func (p *participant) mute(f InFrame) {
	if !slices.Contains([]string{SourceAudio, SourceVideo, SourceScreen}, f.Source) {
		return
	}
	if f.Source == SourceScreen && !f.Muted && p.sources[SourceScreen] != nil {
		p.takeScreen()
	}
	p.muted[f.Source] = f.Muted
	p.room.broadcast(
		p,
		OutFrame{Type: FrameMuted, User: p.user, Device: p.device, Source: f.Source, Muted: new(f.Muted)},
	)
}

// layer picks the simulcast layer this device receives of another's video.
func (p *participant) layer(f InFrame) {
	from := p.room.parts[deviceKey(f.User.String(), f.Device)]
	if from == nil || from == p {
		p.sess.fail(f, ErrorUnknownParticipant, "no such device in the room")
		return
	}
	if !slices.Contains([]string{QualityLow, QualityMedium, QualityHigh}, f.Quality) {
		return
	}
	p.layers[from.key] = f.Quality
	for _, name := range []string{SourceVideo, SourceScreen} {
		if d := p.downs[from.key+" "+name]; d != nil {
			d.setQuality(f.Quality)
		}
	}
}

func (p *participant) quality(publisher string) string {
	if q, ok := p.layers[publisher]; ok {
		return q
	}
	return QualityMedium
}

// tracks are the tracks this device publishes, in source order.
func (p *participant) tracks() []TrackInfo {
	out := []TrackInfo{}
	for _, name := range []string{SourceAudio, SourceVideo, SourceScreen} {
		if p.sources[name] != nil {
			out = append(out, TrackInfo{ID: name, Source: name, Muted: p.muted[name]})
		}
	}
	return out
}

// candidateSender trickles a connection's ICE candidates to its session;
// null ends gathering.
func candidateSender(s *session, pc string) func(*webrtc.ICECandidate) {
	return func(c *webrtc.ICECandidate) {
		if c == nil {
			s.send(OutFrame{Type: FrameCandidate, PC: pc, Candidate: nullCandidate})
			return
		}
		data, err := json.Marshal(c.ToJSON())
		if err != nil {
			return
		}
		s.send(OutFrame{Type: FrameCandidate, PC: pc, Candidate: data})
	}
}

func hasValue(m map[string]string, v string) bool {
	for _, x := range m {
		if x == v {
			return true
		}
	}
	return false
}
