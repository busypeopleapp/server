package call

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"busypeople.tech/server/pkg/integration"
)

// errClosed is an [Attendant] closed.
var errClosed = errors.New("the bot takes no more calls")

// Attendant is a bot's calls, in this process.
type Attendant struct {
	bot  *integration.Bot
	opts Options
	fn   func(context.Context, *Call)

	ctx    context.Context //nolint:containedctx // given to every fn
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mtx    sync.Mutex
	closed bool
	// calls are the calls by presence; nil while joining.
	calls map[string]*Call
}

// Attend makes a bot join every call it is invited to, one going on or the
// call of a meeting it attends, and run fn for each, in its goroutine. fn
// may take longer than the call: ctx only ends with [Attendant.Close] or
// [Attendant.Leave].
//
// It handles the bot's call events, so call it before serving the bot; the
// manifest needs [integration.CallsRead]. Then call [Attendant.Resume]. The
// answers and the end of a call come to the process which gets the events:
// with several behind a webhook, a call still ends by its connection, and
// [Call.Refresh] reads the answers.
func Attend(bot *integration.Bot, opts Options, fn func(ctx context.Context, c *Call)) *Attendant {
	a := &Attendant{bot: bot, opts: opts, fn: fn, calls: map[string]*Call{}}
	a.ctx, a.cancel = context.WithCancel(context.Background())
	bot.OnCallInvited(func(ctx context.Context, e *integration.CallInvitedEvent) error {
		return a.join(ctx, e.Client(), e.Call.ID)
	})
	bot.OnCallConsentChanged(func(_ context.Context, e *integration.CallConsentEvent) error {
		if c := a.call(e.ID); c != nil {
			c.HandleAnswer(e.Participant)
		}
		return nil
	})
	bot.OnCallBotRemoved(func(_ context.Context, e *integration.CallBotRemovedEvent) error {
		if c := a.call(e.ID); c != nil {
			c.stop(ErrRemoved)
		}
		return nil
	})
	bot.OnCallEnded(func(_ context.Context, e *integration.CallEndedEvent) error {
		if c := a.call(e.ID); c != nil {
			c.stop(errStopped)
		}
		return nil
	})
	bot.OnGap(func(ctx context.Context, g *integration.Gap) error {
		return a.resume(ctx, g.Client)
	})
	return a
}

// Resume joins the calls the bot is already invited to or in, in every
// workspace: call it when the bot starts, to come back to the calls it was
// in. It answers the errors of those it could not join.
func (a *Attendant) Resume(ctx context.Context) error {
	list, err := a.bot.Store().List(ctx)
	if err != nil {
		return fmt.Errorf("failed to list the installations: %w", err)
	}
	var errs []error
	for _, in := range list {
		if !slices.Contains(in.Scopes, integration.CallsRead) {
			continue
		}
		client, errClient := a.bot.Client(ctx, in.ID)
		if errClient != nil {
			errs = append(errs, errClient)
			continue
		}
		if err = a.resume(ctx, client); err != nil {
			errs = append(errs, fmt.Errorf("installation %s: %w", in.ID, err))
		}
	}
	return errors.Join(errs...)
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
	return a.Calls()
}

// resume joins the calls of an installation this process is not in.
func (a *Attendant) resume(ctx context.Context, client *integration.Client) error {
	list, err := client.ListCalls(ctx)
	if err != nil {
		return fmt.Errorf("failed to list the calls: %w", err)
	}
	var errs []error
	for _, info := range list {
		errs = append(errs, a.join(ctx, client, info.ID))
	}
	return errors.Join(errs...)
}

// join joins a call, unless this process already did, and runs the bot's
// function.
func (a *Attendant) join(ctx context.Context, client *integration.Client, id string) error {
	a.mtx.Lock()
	if a.closed {
		a.mtx.Unlock()
		return errClosed
	}
	if _, joined := a.calls[id]; joined {
		a.mtx.Unlock()
		return nil
	}
	a.calls[id] = nil
	a.wg.Add(1)
	a.mtx.Unlock()

	c, err := Join(ctx, client, id, a.opts)
	a.mtx.Lock()
	closed := a.closed
	if err != nil {
		delete(a.calls, id)
	} else {
		a.calls[id] = c
	}
	a.mtx.Unlock()
	if err != nil {
		a.wg.Done()
		return err
	}
	if closed {
		c.Close()
	}
	go func() {
		defer a.wg.Done()
		a.fn(a.ctx, c)
		<-c.Done()
		a.mtx.Lock()
		delete(a.calls, id)
		a.mtx.Unlock()
	}()
	return nil
}

// call is a call this process is in.
func (a *Attendant) call(id string) *Call {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	return a.calls[id]
}
