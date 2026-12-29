package call

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call/internal/backoff"
	"busypeople.tech/server/pkg/integration/call/internal/timeline"
)

// DefaultDevice is the name of the bot's connection when
// [Options.Device] is empty.
const DefaultDevice = "bot"

// Errors a call ends with ([Call.Err]).
var (
	// ErrRemoved tells the bot was removed from the call, or may not be
	// in it any more.
	ErrRemoved = errors.New("the bot was removed from the call")
	// ErrReplaced tells another process joined the call as the same bot
	// and device, and took its place.
	ErrReplaced = errors.New("the bot joined the call from elsewhere")
)

// errStopped ends a call the bot leaves, or that ended: no error.
var errStopped = errors.New("the call is over")

const (
	// joinTries is how often joining is tried when the server cannot be
	// reached, and joinPause how long between two.
	joinTries = 3
	joinPause = time.Second
	// stableAfter is how long a connection must last for the backoff to
	// start over.
	stableAfter = 10 * time.Second
	// leaveTimeout is how long leaving a call may take, when the bot gives
	// up on it.
	leaveTimeout = 10 * time.Second
)

// Options are how a bot takes part in calls.
type Options struct {
	// Reason is why the bot joins, by locale, en_US required, in plain
	// text of 500 characters at most. People read it before they answer
	// whether the bot gets their audio.
	Reason map[string]string
	// PrivacyURL is the https address of the bot's privacy terms, by
	// locale, en_US required.
	PrivacyURL map[string]string
	// Device names the bot's connection, 64 characters at most:
	// [DefaultDevice] when empty. A process joining a call with the
	// device of another takes its place.
	Device string
	// OnAnswer, when set, is called when someone answers whether the bot
	// gets their audio, or changes their mind. It must return quickly.
	// With [Join], pass the answers to [Call.HandleAnswer].
	OnAnswer func(c *Call, p integration.CallParticipant)
	// Accept, when set, tells [Attend] whether to join a call, before
	// anyone is asked for their audio; nil joins every call. [Join] ignores
	// it.
	//
	// info is the call as the invitation tells it, without the description
	// of its task ([integration.Client.GetCall] gives it). Return quickly:
	// an event handler has 10 seconds, and an invitation lasts 1 minute.
	// ctx ends with [Attendant.Close] and [Attendant.Leave], which do not
	// wait for Accept: whatever it answers then, the call is neither joined
	// nor refused.
	//
	// Refusing is no error. The bot also leaves a call it is in already, one
	// it comes back to with [Attendant.Resume] or after a gap in its events,
	// even if another of its processes is connected to it: info.State tells
	// them apart.
	//
	// An error neither joins the call nor refuses the invitation. It goes
	// where the errors of joining go: to the bot's error handler, or in
	// those of [Attendant.Resume]. An error that wraps
	// [integration.ErrRetry] has the server deliver a webhook again, and
	// Accept is asked again if the invitation still lasts.
	//
	// With ResumeFor, [Attendant.Resume] and what follows a gap ask Accept
	// again after an error that wraps [integration.ErrRetry], or one of the
	// network or of a server that may pass, and not after another.
	Accept func(ctx context.Context, client *integration.Client, info integration.CallInfo) (Decision, error)
	// ResumeFor is how long [Attendant.Resume] keeps asking the installations
	// whose server does not answer, for example because it restarts too: a
	// few minutes suit most bots. Zero asks each once.
	//
	// Resume then lasts as long, at most, plus its last requests: run it in
	// its goroutine, for the bot to get its events meanwhile.
	//
	// The bot also comes back to its calls after a gap in its events
	// ([integration.Gap]): the installation is then asked for as long, in the
	// background, and its errors are only logged. A call another process took
	// ([ErrReplaced]) is not taken back.
	ResumeFor time.Duration
}

// Decision is whether a bot joins a call ([Options.Accept]): the zero value
// refuses, without a reason.
type Decision struct {
	// Join joins the call.
	Join bool
	// Reason is why the bot refuses, by locale, en_US required, in plain
	// text of 500 characters at most; none when empty. Who invited the bot
	// is notified that it refused, with this reason in their language. It is
	// not sent when the bot joins, nor when it leaves a call it was in.
	Reason map[string]string
}

// Frame is a piece of a speaker's audio.
type Frame struct {
	// At is its place in the call: the time since [Call.Start].
	At time.Duration
	// Duration is its length, 20 ms most often.
	Duration time.Duration
	// Opus is an Opus packet, at 48 kHz.
	Opus []byte
	// Silence tells the frame fills a hole (it is a packet of silence):
	// the person is not connected, or their device sent nothing. Someone
	// muted may send silence of their own.
	Silence bool
}

// Speaker is someone in the call who let the bot get their audio, on one
// of their devices: a person who joins on two devices is two speakers.
type Speaker struct {
	// User is the member, or the guest when External.
	User string
	Name string
	// External tells a guest, from outside the workspace.
	External bool
	// Device is the device they speak from, as their app names it: do not
	// use it as a file name.
	Device string

	timeline *timeline.Timeline
}

// Call is a call the bot is in. It is safe for concurrent use.
type Call struct {
	client *integration.Client
	id     string
	opts   Options
	log    *slog.Logger
	start  time.Time

	ctx  context.Context //nolint:containedctx // the call's own life
	stop context.CancelCauseFunc
	done chan struct{}

	mtx  sync.Mutex
	info integration.CallInfo
	// answers counts those told by events: a read that started before one
	// is out of date.
	answers  int
	speakers []*Speaker
	// timelines are the speakers', by user/device, from their first audio.
	timelines map[string]*timeline.Timeline
	// changed is closed, and replaced, when a speaker is added.
	changed chan struct{}
	ended   bool

	// reached tells the audio was connected once, and blocked how many
	// connections in a row could not be, with addresses refused: only run
	// uses them.
	reached bool
	blocked int
}

// Join joins the call whose invitation is id ([integration.CallInfo.ID]),
// within 1 minute of it, or comes back to a call the bot is in. The call
// goes on once ctx ends, until [Call.Leave] or [Call.Close]. It ignores
// [Options.Accept]: the caller chose already. [Attend] is simpler for a bot
// that takes the calls as they come.
func Join(ctx context.Context, client *integration.Client, id string, opts Options) (*Call, error) {
	return joinWithin(ctx, client, id, opts, joinTries)
}

// ID is the bot's presence in the call ([integration.CallInfo.ID]).
func (c *Call) ID() string {
	return c.id
}

// Client is the client of the installation in the call.
func (c *Call) Client() *integration.Client {
	return c.client
}

// Start is when the bot joined: the position 0 of the frames. A process
// that comes back to a call starts from its own.
func (c *Call) Start() time.Time {
	return c.start
}

// Info is what the call is about, who takes part in it and what they
// answered, as last known: [Call.Refresh] reads it again.
func (c *Call) Info() integration.CallInfo {
	c.mtx.Lock()
	defer c.mtx.Unlock()
	info := c.info
	info.Participants = slices.Clone(info.Participants)
	return info
}

// Refresh reads the call again.
func (c *Call) Refresh(ctx context.Context) (integration.CallInfo, error) {
	for {
		c.mtx.Lock()
		answers := c.answers
		c.mtx.Unlock()
		info, err := c.client.GetCall(ctx, c.id)
		if err != nil {
			return integration.CallInfo{}, err //nolint:wrapcheck // the SDK's own
		}
		c.mtx.Lock()
		current := c.answers == answers
		if current {
			c.info = *info
		}
		c.mtx.Unlock()
		if current {
			return c.Info(), nil
		}
	}
}

// Speakers gives each speaker once, from their first audio, waiting for
// the next until the call is over. Read them at the same time, each in its
// goroutine.
func (c *Call) Speakers() iter.Seq[*Speaker] {
	return func(yield func(*Speaker) bool) {
		for i := 0; ; i++ {
			s := c.speaker(i)
			if s == nil || !yield(s) {
				return
			}
		}
	}
}

// Done is closed once the call is over for the bot.
func (c *Call) Done() <-chan struct{} {
	return c.done
}

// Wait waits until the call is over for the bot, and answers [Call.Err].
func (c *Call) Wait() error {
	<-c.done
	return c.Err()
}

// Err tells why the call is over for the bot: nil while it goes on, once
// it ended, or once the bot left it; [ErrRemoved]; [ErrReplaced]; an error
// matching [integration.ErrAddressRefused] when the media server is only at
// addresses the bot refuses ([integration.WithAddressCheck]), and it left the
// call; else why it could not come back.
func (c *Call) Err() error {
	select {
	case <-c.done:
	default:
		return nil
	}
	if err := context.Cause(c.ctx); !errors.Is(err, errStopped) {
		return err //nolint:wrapcheck // the cause is ours
	}
	return nil
}

// Leave leaves the call: the bot needs another invitation to come back.
func (c *Call) Leave(ctx context.Context) error {
	c.Close()
	return unlessGone(c.client.LeaveCall(ctx, c.id))
}

// Close closes the connection without leaving the call: this process stops
// and another one, or the next, comes back to it ([Attendant.Resume]).
func (c *Call) Close() {
	c.stop(errStopped)
	<-c.done
}

// HandleAnswer takes an answer told by call.consent_changed. [Attend] does
// it.
func (c *Call) HandleAnswer(p integration.CallParticipant) {
	c.mtx.Lock()
	c.answers++
	i := slices.IndexFunc(c.info.Participants, func(o integration.CallParticipant) bool { return o.User == p.User })
	if i < 0 {
		c.info.Participants = append(c.info.Participants, p)
	} else {
		c.info.Participants[i] = p
	}
	c.mtx.Unlock()
	if c.opts.OnAnswer != nil {
		c.opts.OnAnswer(c, p)
	}
}

// Frames gives the audio of the speaker, from the first received to the
// end of the call: one frame follows the other, holes filled with silence.
// They come as people speak, 0.2 s late. A minute of audio waits for a
// slow reader; past it, the oldest is lost. Read it once.
func (s *Speaker) Frames() iter.Seq[Frame] {
	return func(yield func(Frame) bool) {
		for {
			f, ok := s.timeline.Next()
			if !ok || !yield(Frame(f)) {
				return
			}
		}
	}
}

// joinWithin is [Join], with a number of tries when the server cannot be
// reached.
func joinWithin(
	ctx context.Context,
	client *integration.Client,
	id string,
	opts Options,
	tries int,
) (*Call, error) {
	opts.Device = cmp.Or(opts.Device, DefaultDevice)
	access, err := join(ctx, client, id, opts, tries)
	if err != nil {
		return nil, fmt.Errorf("failed to join the call: %w", err)
	}
	c := &Call{
		client: client, id: id, opts: opts, start: time.Now(), info: access.Call,
		log:  client.Logger().With(slog.String("call", access.Call.Call), slog.String("presence", id)),
		done: make(chan struct{}), changed: make(chan struct{}), timelines: map[string]*timeline.Timeline{},
	}
	c.ctx, c.stop = context.WithCancelCause(context.WithoutCancel(ctx))
	go c.run(access)
	return c, nil
}

// run keeps the bot in the call until it is over.
func (c *Call) run(access *integration.CallAccess) {
	defer c.finish()
	attempt := 0
	for {
		opened := time.Now()
		err := c.connect(access)
		if c.ctx.Err() != nil {
			return
		}
		if errors.Is(err, integration.ErrAddressRefused) {
			c.giveUp(err)
			return
		}
		if time.Since(opened) >= stableAfter {
			attempt = 0
		}
		access = nil
		for access == nil {
			delay := backoff.Delay(attempt)
			attempt++
			c.log.InfoContext(c.ctx, "call connection lost, joining again",
				slog.Any("error", err), slog.Duration("in", delay))
			if sleep(c.ctx, delay) != nil {
				return
			}
			access, err = c.client.JoinCall(c.ctx, c.id, integration.CallJoin{Device: c.opts.Device})
			if err != nil && !temporary(err) {
				c.stop(cmp.Or(unlessGone(err), errStopped))
				return
			}
		}
	}
}

// giveUp ends the call when the media server's address is refused, and leaves
// it: nobody should think the bot listens.
func (c *Call) giveUp(err error) {
	c.log.WarnContext(c.ctx, "the media server's address is refused: leaving the call", slog.Any("error", err))
	c.stop(err)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), leaveTimeout)
	defer cancel()
	if err = unlessGone(c.client.LeaveCall(ctx, c.id)); err != nil {
		c.log.WarnContext(ctx, "failed to leave the call", slog.Any("error", err))
	}
}

// finish ends the speakers' audio, then the call.
func (c *Call) finish() {
	c.mtx.Lock()
	c.ended = true
	for _, t := range c.timelines {
		t.End()
	}
	close(c.changed)
	c.mtx.Unlock()
	close(c.done)
}

// speaker waits for the speaker of an index; nil once the call is over.
func (c *Call) speaker(i int) *Speaker {
	for {
		c.mtx.Lock()
		changed, ended := c.changed, c.ended
		var s *Speaker
		if i < len(c.speakers) {
			s = c.speakers[i]
		}
		c.mtx.Unlock()
		if s != nil || ended {
			return s
		}
		<-changed
	}
}

// timelineOf is the timeline of a user's device, and whether it is new.
func (c *Call) timelineOf(user, device string) (*timeline.Timeline, bool) {
	c.mtx.Lock()
	defer c.mtx.Unlock()
	key := user + "/" + device
	if t := c.timelines[key]; t != nil {
		return t, false
	}
	t := timeline.New(c.start)
	c.timelines[key] = t
	if c.ended {
		t.End()
	}
	return t, true
}

// addSpeaker gives a new speaker to the bot, once their name is known.
func (c *Call) addSpeaker(user, device string, t *timeline.Timeline) {
	p, known := c.participant(user)
	if !known {
		if _, err := c.Refresh(c.ctx); err != nil {
			c.log.WarnContext(c.ctx, "failed to read who speaks", slog.String("user", user), slog.Any("error", err))
		}
		p, _ = c.participant(user)
	}
	c.mtx.Lock()
	defer c.mtx.Unlock()
	c.speakers = append(c.speakers, &Speaker{
		User: user, Name: p.Name, External: p.External, Device: device, timeline: t,
	})
	if !c.ended {
		close(c.changed)
		c.changed = make(chan struct{})
	}
}

// participant finds someone in the call.
func (c *Call) participant(user string) (integration.CallParticipant, bool) {
	c.mtx.Lock()
	defer c.mtx.Unlock()
	for _, p := range c.info.Participants {
		if p.User == user {
			return p, true
		}
	}
	return integration.CallParticipant{}, false
}

// join asks the API for a call's access.
func join(
	ctx context.Context,
	client *integration.Client,
	id string,
	opts Options,
	tries int,
) (*integration.CallAccess, error) {
	in := integration.CallJoin{Device: opts.Device, Reason: opts.Reason, PrivacyURL: opts.PrivacyURL}
	for try := 1; ; try++ {
		access, err := client.JoinCall(ctx, id, in)
		if err == nil {
			return access, nil
		}
		apiErr, ok := errors.AsType[*integration.APIError](err)
		switch {
		case ok && apiErr.Status == http.StatusConflict && apiErr.Type == "Conflict" && in.Reason != nil:
			// The bot is in the call already, and joined it with other texts
			// (another version of it): they stay as people read them.
			in.Reason, in.PrivacyURL = nil, nil
		case try >= tries || !temporary(err) || sleep(ctx, joinPause) != nil:
			return nil, err //nolint:wrapcheck // the SDK's own
		}
	}
}

// unlessGone is the error of joining again, leaving or refusing a call: none
// when the bot is no longer in it.
func unlessGone(err error) error {
	if apiErr, ok := errors.AsType[*integration.APIError](err); ok && gone(apiErr) {
		return nil
	}
	return err
}

// temporary tells an error of the API may not last: trying again helps.
func temporary(err error) bool {
	if errors.Is(err, integration.ErrAddressRefused) {
		return false
	}
	if apiErr, ok := errors.AsType[*integration.APIError](err); ok {
		return apiErr.Status == http.StatusTooManyRequests || apiErr.Status >= http.StatusInternalServerError
	}
	if tokenErr, ok := errors.AsType[*integration.TokenError](err); ok {
		return tokenErr.Status == http.StatusTooManyRequests || tokenErr.Status >= http.StatusInternalServerError
	}
	return true
}

// gone tells the call ended, or the bot is no longer in it.
func gone(err *integration.APIError) bool {
	return err.Status == http.StatusGone || err.Status == http.StatusNotFound
}

// sleep waits d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
