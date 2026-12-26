package sfu

import (
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxAnswerNumber caps the number of an answer in a refuse_audio frame,
	// far above what a person reaches.
	MaxAnswerNumber = 1 << 30
	// maxUnknownBots caps the bots the API told nothing of that a person may
	// refuse in a room.
	maxUnknownBots = 8
)

// person is someone in a call, on all their devices.
type person struct {
	user  types.IDV7
	guest bool
}

// answer is what the SFU holds of a person's answer to a bot.
type answer struct {
	number   int64
	accepted bool
	// here tells it was refused with this SFU, the API having recorded
	// nothing newer since.
	here bool
}

// consent is who lets a bot hear them: nobody, until the API tells.
type consent struct {
	// known tells the API told of the bot.
	known   bool
	answers map[person]answer
}

// refusal is an answer of someone to a bot of a call, given to this SFU.
type refusal struct {
	call, bot types.IDV7
	who       person
}

// refused is when, and after which answer.
type refused struct {
	number int64
	at     time.Time
}

// ChangeBot implements [callcontrol.Handler]: it applies the answers people
// gave to a bot, and closes the session of one that left.
func (i *Instance) ChangeBot(b callcontrol.BotChanged) {
	i.mu.Lock()
	if b.Left != "" {
		now := time.Now()
		for id, at := range i.gone {
			if now.Sub(at) > roomtoken.TTL {
				delete(i.gone, id)
			}
		}
		i.gone[b.Bot] = now
	}
	r := i.rooms[b.Call]
	i.mu.Unlock()
	if r != nil {
		r.call(func() { r.changeBot(b) })
	}
}

// keepRefusal remembers a refusal for as long as its call may last: its room
// may close and open again before the API recorded it.
func (i *Instance) keepRefusal(of refusal, number int64) {
	now := time.Now()
	i.mu.Lock()
	defer i.mu.Unlock()
	for other, r := range i.refusals {
		if now.Sub(r.at) > i.cfg.Timings.MaxCall {
			delete(i.refusals, other)
		}
	}
	i.refusals[of] = refused{number: number, at: now}
}

func (i *Instance) dropRefusal(of refusal) {
	i.mu.Lock()
	defer i.mu.Unlock()
	delete(i.refusals, of)
}

// consent is who lets a bot hear them in the room, with what they refused
// before it opened.
func (r *room) consent(bot types.IDV7) *consent {
	c := r.consents[bot]
	if c != nil {
		return c
	}
	c = &consent{answers: map[person]answer{}}
	r.instance.mu.Lock()
	for of, at := range r.instance.refusals {
		if of.call == r.callID && of.bot == bot {
			c.answers[of.who] = answer{number: at.number, here: true}
		}
	}
	r.instance.mu.Unlock()
	r.consents[bot] = c
	return c
}

// changeBot applies what the API tells of a bot, then tells the apps.
func (r *room) changeBot(b callcontrol.BotChanged) {
	if r.closed {
		return
	}
	if b.Left != "" {
		delete(r.consents, b.Bot)
		if p := r.bot(b.Bot); p != nil {
			if p.sess != nil {
				p.sess.close(CloseRemoved, removedReason)
				p.sess = nil
			}
			r.remove(p, "removed")
		}
		r.tellBot(b.Bot, b.Left, b.Notify, nil)
		return
	}
	c := r.consent(b.Bot)
	c.known = true
	var people []person
	for _, a := range b.Answers {
		who := person{a.User, a.Guest}
		people = append(people, who)
		had, ok := c.answers[who]
		// An answer never undoes a later one, nor an accepted answer the
		// refusal that followed it.
		if ok && (a.Number < had.number || a.Number == had.number && a.Accepted) {
			continue
		}
		c.answers[who] = answer{number: a.Number, accepted: a.Accepted}
		if had.here {
			r.instance.dropRefusal(refusal{r.callID, b.Bot, who})
		}
	}
	r.syncBot(b.Bot)
	r.tellBot(b.Bot, "", b.Notify, people)
}

// refuseAudio cuts the audio of a person to a bot, on all their devices, at
// once and whatever the API knows, and reports it to the API.
func (r *room) refuseAudio(p *participant, f InFrame) {
	who := person{p.user, p.guest}
	if f.Bot.Zero() || r.consents[f.Bot] == nil && r.unknownRefused(who) >= maxUnknownBots {
		p.sess.fail(f, ErrorUnknownBot, "no such bot in the call")
		return
	}
	c := r.consent(f.Bot)
	had, answered := c.answers[who]
	number := max(had.number, min(f.AnswerNumber, MaxAnswerNumber))
	c.answers[who] = answer{number: number, here: true}
	r.syncBot(f.Bot)
	if !answered || !had.here || had.number != number {
		r.instance.keepRefusal(refusal{r.callID, f.Bot, who}, number)
		r.instance.control.AudioRefused(callcontrol.AudioRefused{
			Workspace: r.workspace, Call: r.callID, Bot: f.Bot, User: who.user, Guest: who.guest, Number: number,
		})
		if !r.instance.control.Connected() {
			// The API tells once it recorded it; it cannot now.
			notify := callcontrol.NotifyPerson
			if had.accepted {
				notify = callcontrol.NotifyRoom
			}
			r.tellBot(f.Bot, "", notify, []person{who})
		}
	}
	if r.bot(f.Bot) == nil {
		p.sess.fail(f, ErrorUnknownBot, "no such bot in the call")
		return
	}
	p.sess.send(OutFrame{Type: FrameAudioRefused, Re: f.ID, Bot: f.Bot, AnswerNumber: new(number)})
}

// unknownRefused counts the bots a person refused that the API told nothing
// of.
func (r *room) unknownRefused(who person) int {
	n := 0
	for _, c := range r.consents {
		if _, ok := c.answers[who]; ok && !c.known {
			n++
		}
	}
	return n
}

// hears tells whether a bot may hear a person: they accepted it.
func (r *room) hears(bot types.IDV7, p *participant) bool {
	c := r.consents[bot]
	return c != nil && c.answers[person{p.user, p.guest}].accepted
}

// bot is a bot in the room; nil when it is not there.
func (r *room) bot(id types.IDV7) *participant {
	for _, p := range r.parts {
		if p.bot == id {
			return p
		}
	}
	return nil
}

// people counts the devices of people in the room: bots do not keep it.
func (r *room) people() int {
	n := 0
	for _, p := range r.parts {
		if p.bot.Zero() {
			n++
		}
	}
	return n
}

// syncBot forwards to a bot the audio of those who accept it, and nothing
// else.
func (r *room) syncBot(id types.IDV7) {
	b := r.bot(id)
	if b == nil {
		return
	}
	before := len(b.downs)
	changed := false
	for _, d := range b.downs {
		if !b.takes(d.src) {
			b.unsubscribe(d.src)
			changed = true
		}
	}
	left := len(b.downs)
	for _, p := range r.parts {
		for _, src := range p.sources {
			if p != b {
				b.subscribe(src)
			}
		}
	}
	if changed || len(b.downs) != left {
		r.instance.logger.Debug("a bot hears other people", zap.Stringer("call", r.callID),
			zap.Stringer("bot", id), zap.Int("before", before), zap.Int("now", len(b.downs)))
		b.negotiate()
	}
}

// tellBot tells the apps to read a bot and their answers again: everyone, or
// the devices of `people`.
func (r *room) tellBot(id types.IDV7, reason, notify string, people []person) {
	f := OutFrame{Type: FrameBotsChanged, Call: r.callID, Bot: id, Reason: reason}
	switch notify {
	case callcontrol.NotifyRoom:
		r.broadcast(nil, f)
	case callcontrol.NotifyPerson:
		for _, who := range people {
			for _, p := range r.parts {
				if p.bot.Zero() && p.sess != nil && p.user == who.user && p.guest == who.guest {
					p.sess.send(f)
				}
			}
		}
	}
}

// tellBotState tells the API that a bot reached the room, or lost it.
func (r *room) tellBotState(p *participant, connected bool) {
	r.instance.control.BotState(callcontrol.BotState{
		Workspace: r.workspace, Call: r.callID, Bot: p.bot, Connected: connected, At: time.Now().UnixMicro(),
	})
}

// takes tells whether a device may receive a source: a bot gets the audio of
// those who accepted it, a person everything.
func (p *participant) takes(src *source) bool {
	return p.bot.Zero() || src.audio() && p.room.hears(p.bot, src.owner)
}

// frameFor is a frame to everyone as a device gets it, and whether it gets
// it: a bot learns nothing of the videos and screens, of how loud those it
// does not hear are, nor of the answers.
func (p *participant) frameFor(f OutFrame) (OutFrame, bool) {
	if p.bot.Zero() {
		return f, true
	}
	switch f.Type {
	case FrameBotsChanged:
		return f, false
	case FrameMuted:
		return f, f.Source == SourceAudio
	case FrameSpeaking:
		from := p.room.parts[deviceKey(f.User.String(), f.Device)]
		return f, from != nil && p.room.hears(p.bot, from)
	case FrameTracks:
		f.Tracks = audioOnly(f.Tracks)
	}
	return f, true
}

// audioOnly leaves the audio of a list of tracks.
func audioOnly(tracks []TrackInfo) []TrackInfo {
	out := []TrackInfo{}
	for _, t := range tracks {
		if t.Source == SourceAudio {
			out = append(out, t)
		}
	}
	return out
}
