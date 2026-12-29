package call

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"busypeople.tech/server/pkg/integration"
)

// errClosed is an [Attendant] closed.
var errClosed = errors.New("the bot takes no more calls")

// errAccept is an error of [Options.Accept].
var errAccept = errors.New("failed to choose whether to join the call")

// Attendant is a bot's calls, in this process.
type Attendant struct {
	bot  *integration.Bot
	opts Options
	fn   func(context.Context, *Call)

	ctx    context.Context //nolint:containedctx // given to every fn
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// open ends once no call is joined any more: before ctx with
	// [Attendant.Leave].
	open   context.Context //nolint:containedctx // bounds Options.Accept
	refuse context.CancelFunc

	mtx    sync.Mutex
	closed bool
	// calls are the calls by presence; nil while accepting and joining.
	calls map[string]*Call
	// resumptions are those going on.
	resumptions map[*resumption]struct{}
	// replaced are the calls another process took: a gap in the events does
	// not take them back, with [Options.ResumeFor].
	replaced map[string]struct{}
}

// Attend makes a bot join every call it is invited to, one going on or the
// call of a meeting it attends, but those [Options.Accept] refuses, and run
// fn for each, in its goroutine. fn
// may take longer than the call: ctx only ends with [Attendant.Close] or
// [Attendant.Leave].
//
// It handles the bot's call events, so call it before serving the bot; the
// manifest needs [integration.CallsRead]. Then call [Attendant.Resume], which
// lasts with [Options.ResumeFor]: give it a goroutine. The answers and the end
// of a call come to the process which gets the events: with several behind a
// webhook, a call still ends by its connection, and [Call.Refresh] reads the
// answers.
func Attend(bot *integration.Bot, opts Options, fn func(ctx context.Context, c *Call)) *Attendant {
	a := &Attendant{
		bot: bot, opts: opts, fn: fn,
		calls: map[string]*Call{}, resumptions: map[*resumption]struct{}{}, replaced: map[string]struct{}{},
	}
	a.ctx, a.cancel = context.WithCancel(context.Background())
	a.open, a.refuse = context.WithCancel(a.ctx)
	bot.OnCallInvited(func(ctx context.Context, e *integration.CallInvitedEvent) error {
		return a.join(ctx, e.Client(), e.Call, nil)
	})
	bot.OnCallConsentChanged(func(_ context.Context, e *integration.CallConsentEvent) error {
		if c := a.call(e.ID); c != nil {
			c.HandleAnswer(e.Participant)
		}
		return nil
	})
	bot.OnCallBotRemoved(func(_ context.Context, e *integration.CallBotRemovedEvent) error {
		a.over(e.ID)
		if c := a.call(e.ID); c != nil {
			c.stop(ErrRemoved)
		}
		return nil
	})
	bot.OnCallEnded(func(_ context.Context, e *integration.CallEndedEvent) error {
		a.over(e.ID)
		if c := a.call(e.ID); c != nil {
			c.stop(errStopped)
		}
		return nil
	})
	bot.OnGap(a.catchUp)
	return a
}

// Calls are the calls the bot is in.
func (a *Attendant) Calls() []*Call {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	out := make([]*Call, 0, len(a.calls))
	for _, c := range a.calls {
		if c != nil {
			out = append(out, c)
		}
	}
	return out
}

// Close stops the bot's calls without leaving them, and waits for their
// functions: a next process comes back to them ([Attendant.Resume]). No
// call is joined any more.
func (a *Attendant) Close() {
	for _, c := range a.close() {
		c.Close()
	}
	a.cancel()
	a.wg.Wait()
}

// Leave leaves the bot's calls, and waits for their functions, at most
// until ctx ends. No call is joined any more.
func (a *Attendant) Leave(ctx context.Context) error {
	var errs []error
	for _, c := range a.close() {
		errs = append(errs, c.Leave(ctx))
	}
	finished := make(chan struct{})
	go func() {
		a.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-ctx.Done():
		errs = append(errs, ctx.Err())
	}
	a.cancel()
	return errors.Join(errs...)
}

// close refuses new calls, and answers those going on.
func (a *Attendant) close() []*Call {
	a.mtx.Lock()
	a.closed = true
	a.mtx.Unlock()
	a.refuse()
	return a.Calls()
}

// join joins a call, unless this process already did or the bot refuses
// it, and runs the bot's function.
//
// r is the resumption that found the call, nil without one.
func (a *Attendant) join(
	ctx context.Context,
	client *integration.Client,
	info integration.CallInfo,
	r *resumption,
) error {
	id := info.ID
	if reserved, err := a.reserve(id, r); !reserved {
		return err
	}
	joined := false
	defer func() {
		if !joined {
			a.forget(id)
		}
	}()
	accepted, err := a.accept(ctx, client, info)
	if err != nil || !accepted {
		return err
	}
	// Only now: Close and Leave do not wait for Accept.
	if !a.admit() {
		return errClosed
	}
	tries := joinTries
	if r != nil && a.opts.ResumeFor > 0 {
		tries = 1 // The resumption tries again itself.
	}
	c, err := joinWithin(ctx, client, id, a.opts, tries)
	if err != nil {
		a.wg.Done()
		return err
	}
	joined = true
	a.mtx.Lock()
	closed := a.closed
	a.calls[id] = c
	delete(a.replaced, id)
	a.mtx.Unlock()
	if closed {
		c.Close()
	}
	go func() {
		defer a.wg.Done()
		a.fn(a.ctx, c)
		<-c.Done()
		a.lose(id, c.Err())
	}()
	return nil
}

// reserve takes a call for one join at a time: false when this process is in
// it, or about to be, or when r must not join it, and an error when it takes
// no more calls.
func (a *Attendant) reserve(id string, r *resumption) (bool, error) {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	if a.closed {
		return false, errClosed
	}
	if _, taken := a.calls[id]; taken {
		return false, nil
	}
	if r != nil {
		if _, skipped := r.skip[id]; skipped {
			return false, nil
		}
	}
	a.calls[id] = nil
	return true, nil
}

// accept asks the bot whether to join a call, and refuses it if not.
func (a *Attendant) accept(
	ctx context.Context,
	client *integration.Client,
	info integration.CallInfo,
) (bool, error) {
	if a.opts.Accept == nil {
		return true, nil
	}
	asked, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(a.open, cancel)()
	decision, err := a.opts.Accept(asked, client, info)
	switch {
	case a.open.Err() != nil:
		// The next process decides.
		return false, errClosed
	case err != nil:
		return false, fmt.Errorf("%w: %w", errAccept, err)
	case decision.Join:
		return true, nil
	}
	if err = unlessGone(client.RefuseCall(ctx, info.ID, decision.Reason)); err != nil {
		return false, fmt.Errorf("failed to refuse the call: %w", err)
	}
	return false, nil
}

// admit counts a call to wait for, unless the bot takes no more calls.
func (a *Attendant) admit() bool {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	if a.closed {
		return false
	}
	a.wg.Add(1)
	return true
}

// forget drops a call this process did not join.
func (a *Attendant) forget(id string) {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	delete(a.calls, id)
}

// lose drops a call this process was in, and that the resumptions going on
// must not join again: it left it, or another process took it. err is why it
// is over ([Call.Err]).
func (a *Attendant) lose(id string, err error) {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	delete(a.calls, id)
	if errors.Is(err, ErrReplaced) {
		a.replaced[id] = struct{}{}
	}
	for r := range a.resumptions {
		r.skip[id] = struct{}{}
	}
}

// over forgets that another process took a call: nobody is in it any more.
func (a *Attendant) over(id string) {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	delete(a.replaced, id)
}

// call is a call this process is in.
func (a *Attendant) call(id string) *Call {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	return a.calls[id]
}
