package sfu

import (
	"maps"
	"slices"
	"sync"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

// room is the room of a call. Its state changes only on its loop: frames,
// WebRTC callbacks and timers queue work with do (or call, to wait for it).
type room struct {
	instance  *Instance
	workspace types.IDV7
	chat      types.IDV7
	callID    types.IDV7

	mu      sync.Mutex
	queue   []func()
	wake    chan struct{}
	stopped bool

	// The fields below belong to the loop.
	parts map[string]*participant
	// consents are who lets each bot hear them, by bot.
	consents map[types.IDV7]*consent
	closed   bool
	timers   []*time.Timer
	// endsAt is when the room ends as the workspace runs out of its monthly
	// call hours (Unix seconds, 0: never), from the newest room token, and
	// quota its timer.
	endsAt int64
	quota  *time.Timer
}

func newRoom(i *Instance, c roomtoken.Claims) *room {
	r := &room{
		instance:  i,
		workspace: c.Workspace,
		chat:      c.Chat,
		callID:    c.Call,
		wake:      make(chan struct{}, 1),
		parts:     map[string]*participant{},
		consents:  map[types.IDV7]*consent{},
	}
	go r.loop()
	r.timers = append(r.timers,
		time.AfterFunc(i.cfg.Timings.MaxCall, func() {
			r.do(func() { r.end(CloseCallEnded, EndExpired) })
		}),
	)
	go r.tickSpeaking()
	go r.tickLayers()
	RoomsActive.Inc()
	return r
}

// do queues work on the loop; false once the room is closed.
func (r *room) do(f func()) bool {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return false
	}
	r.queue = append(r.queue, f)
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
	return true
}

// call runs work on the loop and waits for it.
func (r *room) call(f func()) {
	done := make(chan struct{})
	if r.do(func() { defer close(done); f() }) {
		<-done
	}
}

func (r *room) loop() {
	for range r.wake {
		for {
			r.mu.Lock()
			work := r.queue
			r.queue = nil
			stopped := r.stopped
			r.mu.Unlock()
			if len(work) == 0 {
				if stopped {
					return
				}
				break
			}
			for _, f := range work {
				f()
			}
		}
	}
}

func (r *room) tickSpeaking() {
	t := time.NewTicker(r.instance.cfg.Timings.Speaking)
	defer t.Stop()
	for range t.C {
		if !r.do(r.speaking) {
			return
		}
	}
}

// tickLayers checks the simulcast layers every [layerCheckInterval].
func (r *room) tickLayers() {
	t := time.NewTicker(layerCheckInterval)
	defer t.Stop()
	for range t.C {
		if !r.do(r.checkLayers) {
			return
		}
	}
}

// checkLayers moves the forwarded tracks off the simulcast layers that
// paused, and back to the layers they asked for once those send steadily
// again. Tracks that keep their layer are left alone.
func (r *room) checkLayers() {
	for _, p := range r.parts {
		for _, src := range p.sources {
			if src.simulcast() {
				src.refreshWants()
			}
		}
	}
}

// Results of a join.
const (
	joinOK = iota
	joinClosed
	joinFull
)

// join takes a session in, as a new device or taking over the device's
// previous session. A new person is refused once the room has as many as
// the token allows.
func (r *room) join(s *session, re *int64) int {
	if r.closed {
		return joinClosed
	}
	key := deviceKey(s.claims.User.String(), s.claims.Device)
	p := r.parts[key]
	fresh := p == nil
	if fresh && r.full(s.claims) {
		return joinFull
	}
	if fresh {
		p = newParticipant(r, s.claims)
		r.parts[key] = p
	} else {
		p.takeOver()
	}
	r.scheduleEnd(s.claims.EndsAt)
	p.kind = s.claims.Kind
	p.sess = s
	p.issuedAt, p.keyID = s.claims.IssuedAt, s.claims.KeyID
	p.gen++
	if p.bot.Zero() {
		r.instance.control.DeviceBack(r.callID, p.user, p.device)
	}
	s.send(OutFrame{Type: FrameJoined, Re: re, Session: s.id, Participants: r.others(p)})
	RoomsJoinsTotal.Inc()
	if fresh {
		RoomsParticipants.Inc()
		if p.bot.Zero() {
			r.broadcast(p, OutFrame{Type: FrameParticipantJoined, User: p.user, Device: p.device})
		} else {
			r.tellBotState(p, true)
		}
	}
	if err := p.connect(s); err != nil {
		r.instance.logger.Error("failed to set up the peer connections", zap.Error(err))
		s.close(CloseFailure, "SFU failure")
	}
	return joinOK
}

// full tells whether a person would exceed the room's size: devices of
// people already in the room always get in, and bots, which do not count.
func (r *room) full(c roomtoken.Claims) bool {
	if c.MaxPeople <= 0 || !c.Bot.Zero() {
		return false
	}
	people := map[types.IDV7]bool{}
	for _, q := range r.parts {
		if q.bot.Zero() {
			people[q.user] = true
		}
	}
	return !people[c.User] && int64(len(people)) >= c.MaxPeople
}

// handle runs a media frame of a session still current.
func (r *room) handle(s *session, f InFrame) {
	p := r.parts[deviceKey(s.claims.User.String(), s.claims.Device)]
	if p == nil || p.sess != s {
		return
	}
	if !p.bot.Zero() && f.Type != FrameSubscribeAnswer && f.Type != FrameCandidate {
		if f.Type == FramePublishOffer {
			s.fail(f, ErrorKindNotAllowed, "a bot only listens")
		}
		return
	}
	switch f.Type {
	case FrameRefuseAudio:
		r.refuseAudio(p, f)
	case FramePublishOffer:
		p.publishOffer(f)
	case FrameSubscribeAnswer:
		p.subscribeAnswer(f)
	case FrameCandidate:
		p.candidate(f)
	case FrameMute:
		p.mute(f)
	case FrameLayer:
		p.layer(f)
	}
}

// detach notes that a session ended: the device leaves now, or after the
// grace period unless it joins again.
func (r *room) detach(s *session, leaving bool) {
	p := r.parts[deviceKey(s.claims.User.String(), s.claims.Device)]
	if p == nil || p.sess != s {
		return
	}
	p.sess = nil
	if leaving {
		r.remove(p, "left")
		if !p.bot.Zero() {
			r.tellBotState(p, false)
		}
		return
	}
	r.wait(p)
}

// wait keeps a device that lost its session for the grace period, unless it
// joins again.
func (r *room) wait(p *participant) {
	var grace *time.Timer
	grace = time.AfterFunc(r.instance.cfg.Timings.Grace, func() {
		r.do(func() {
			if r.parts[p.key] == p && p.sess == nil && p.grace == grace {
				r.remove(p, "timeout")
				if p.bot.Zero() {
					r.instance.deviceGone(r, p)
				} else {
					r.tellBotState(p, false)
				}
			}
		})
	})
	p.grace = grace
}

// remove takes a device out of the room, for a reason (left, timeout,
// removed).
func (r *room) remove(p *participant, reason string) {
	r.flushBytes()
	p.closePeers()
	delete(r.parts, p.key)
	RoomsParticipants.Dec()
	RoomsLeavesTotal.Inc(reason)
	for name := range p.sources {
		MediaTracks.Dec(name)
	}
	for _, q := range r.parts {
		for _, src := range p.sources {
			q.unsubscribe(src)
		}
	}
	if p.bot.Zero() {
		r.broadcast(nil, OutFrame{Type: FrameParticipantLeft, User: p.user, Device: p.device})
	}
	for _, q := range r.parts {
		q.negotiate()
	}
	switch {
	case len(r.parts) == 0:
		r.finish()
	case p.bot.Zero() && r.people() == 0:
		// Only bots are left: the call is over.
		r.end(CloseCallEnded, EndEnded)
	}
}

// renewed notes that a session goes on with another token.
func (r *room) renewed(s *session, c roomtoken.Claims) {
	p := r.parts[deviceKey(c.User.String(), c.Device)]
	if p == nil || p.sess != s {
		return
	}
	p.issuedAt, p.keyID = c.IssuedAt, c.KeyID
	if !r.instance.setup.Load().holds(p.keyID) {
		r.dropSession(p)
	}
}

// dropKeys ends the sessions opened with a key that is gone.
func (r *room) dropKeys() {
	current := r.instance.setup.Load()
	for _, p := range r.parts {
		if !current.holds(p.keyID) {
			r.dropSession(p)
		}
	}
}

// dropSession closes a device's session with 4401, and stops its media at
// once. The device stays, with its mute state, for the grace period: it
// comes back with another token.
func (r *room) dropSession(p *participant) {
	p.closePeers()
	if p.sess == nil {
		return
	}
	p.sess.close(CloseUnauthorized, "room token no longer valid")
	p.sess = nil
	r.wait(p)
}

// finishIfEmpty closes a room opened for someone who did not get in.
func (r *room) finishIfEmpty() {
	if len(r.parts) == 0 && !r.closed {
		r.finish()
	}
}

// removeGuest takes the devices of a guest out of the room, their sessions
// closed with 4403, or only `device`, with 4401: those that did not join
// again with a token signed after `issuedBefore`.
func (r *room) removeGuest(guest types.IDV7, device string, issuedBefore int64) {
	code, reason := CloseRemoved, removedReason
	if device != "" {
		code, reason = CloseUnauthorized, "left the call"
	}
	for _, p := range slices.Collect(maps.Values(r.parts)) {
		if !p.guest || p.user != guest || p.issuedAt > issuedBefore || device != "" && p.device != device {
			continue
		}
		if p.sess != nil {
			p.sess.close(code, reason)
			p.sess = nil
		}
		r.remove(p, "removed")
	}
}

// end closes every session of the room, and the room.
func (r *room) end(code int, reason string) {
	if r.closed {
		return
	}
	r.flushBytes()
	for _, p := range r.parts {
		if p.sess != nil {
			p.sess.close(code, reason)
			p.sess = nil
		}
		p.closePeers()
		for name := range p.sources {
			MediaTracks.Dec(name)
		}
	}
	RoomsParticipants.Add(-float64(len(r.parts)))
	RoomsLeavesTotal.Add(float64(len(r.parts)), "call_ended")
	r.parts = map[string]*participant{}
	r.finish()
}

// scheduleEnd sets when the room ends for the workspace's call hours, from
// the newest room token (0 lifts it). The API ends the call then, as
// `quota`.
func (r *room) scheduleEnd(endsAt int64) {
	if endsAt == r.endsAt {
		return
	}
	r.endsAt = endsAt
	if r.quota != nil {
		r.quota.Stop()
		r.quota = nil
	}
	if endsAt == 0 {
		return
	}
	r.quota = time.AfterFunc(time.Until(time.Unix(endsAt, 0)), func() {
		r.do(func() {
			if r.closed || r.endsAt != endsAt {
				return
			}
			r.end(CloseCallEnded, EndQuota)
			r.instance.control.QuotaReached(callcontrol.QuotaReached{
				Workspace: r.workspace, Chat: r.chat, Call: r.callID,
			})
		})
	})
}

func (r *room) finish() {
	if !r.closed {
		RoomsActive.Dec()
	}
	r.closed = true
	for _, t := range r.timers {
		t.Stop()
	}
	if r.quota != nil {
		r.quota.Stop()
	}
	r.instance.dropRoom(r)
	r.mu.Lock()
	r.stopped = true
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// others are the devices of people in the room but p, with their tracks: the
// audio ones only for a bot.
func (r *room) others(p *participant) []ParticipantInfo {
	out := []ParticipantInfo{}
	for _, q := range r.parts {
		if q == p || !q.bot.Zero() {
			continue
		}
		tracks := q.tracks()
		if !p.bot.Zero() {
			tracks = audioOnly(tracks)
		}
		out = append(out, ParticipantInfo{User: q.user, Device: q.device, Tracks: tracks})
	}
	return out
}

// devices are the devices in the room, for the API.
func (r *room) devices() []callcontrol.Device {
	out := make([]callcontrol.Device, 0, len(r.parts))
	for _, p := range r.parts {
		out = append(out, callcontrol.Device{User: p.user, Device: p.device, Guest: p.guest, Bot: p.bot})
	}
	return out
}

// broadcast sends a frame to every connected device but `except`.
func (r *room) broadcast(except *participant, f OutFrame) {
	for _, q := range r.parts {
		if q == except || q.sess == nil {
			continue
		}
		if own, ok := q.frameFor(f); ok {
			q.sess.send(own)
		}
	}
}

// flushBytes adds the media bytes counted since the last flush to the
// metrics and to the load: packets only bump atomic counters, the metrics are touched here,
// on each speaking tick.
func (r *room) flushBytes() {
	for _, p := range r.parts {
		for _, src := range p.sources {
			src.flushBytes()
		}
		for _, dt := range p.downs {
			r.instance.sent.Add(dt.flushBytes())
		}
	}
}

// speaking tells the room the audio levels that changed.
func (r *room) speaking() {
	r.flushBytes()
	for _, p := range r.parts {
		src := p.sources[SourceAudio]
		if src == nil {
			continue
		}
		level := src.takeLevel()
		if level == src.lastLevel {
			continue
		}
		src.lastLevel = level
		r.broadcast(nil, OutFrame{Type: FrameSpeaking, User: p.user, Device: p.device, Level: new(level)})
	}
}

func deviceKey(user, device string) string {
	return user + "/" + device
}
