package call

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"sync"
	"syscall"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call/internal/backoff"
)

// resumeLimit is how many installations [Attendant.Resume] asks at once, with
// [Options.ResumeFor].
const resumeLimit = 16

// resumption is an [Attendant.Resume] going on, or what follows a gap in the
// events of an installation, with [Options.ResumeFor].
type resumption struct {
	// until is when to stop trying again.
	until time.Time
	// slots are held by the installations being asked, not by those waiting
	// to be asked again.
	slots chan struct{}
	// skip are the calls not to join, under [Attendant.mtx]: those this
	// process was in and lost since it started, those whose error lasts and,
	// after a gap, those another process took before.
	skip map[string]struct{}
}

// Resume joins the calls the bot is already invited to or in, in every
// workspace: call it when the bot starts, to come back to the calls it was
// in. [Options.Accept] is asked for each: the bot leaves those it refuses.
//
// It asks each installation once, or for [Options.ResumeFor]. It then asks
// again those that failed for a reason that may pass (no answer, a network
// error, a 5xx, a 429), each on its own: after 0.5 s, doubling up to 30 s, and
// at least the Retry-After the server gives. An installation that answered is
// not asked again, unless one of its calls could not be joined. A call this
// process left meanwhile, or that another one took ([ErrReplaced]), is not
// joined again.
//
// It returns once it joined all the calls, or gave up: with the last error of
// each installation that did not answer, and of each call it could not join.
// It also stops when ctx ends, and with [Attendant.Close] and
// [Attendant.Leave]. With ResumeFor, the failed tries are logged
// ([integration.WithLogger]).
func (a *Attendant) Resume(ctx context.Context) error {
	r := a.startResuming()
	defer a.stopResuming(r)
	list, err := a.bot.Store().List(ctx)
	if err != nil {
		return fmt.Errorf("failed to list the installations: %w", err)
	}
	ctx, cancel := a.whileOpen(ctx)
	defer cancel()

	errs := make([]error, len(list))
	var wg sync.WaitGroup
	for i, in := range list {
		if !slices.Contains(in.Scopes, integration.CallsRead) {
			continue
		}
		// Taken here, the installations are first asked in order.
		if err = r.take(ctx); err != nil {
			errs[i] = fmt.Errorf("installation %s: %w", in.ID, err)
			continue
		}
		wg.Go(func() {
			if errResume := a.resume(ctx, r, in.ID); errResume != nil {
				errs[i] = fmt.Errorf("installation %s: %w", in.ID, errResume)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// catchUp comes back to the calls of an installation after a gap in its
// events: once, or in the background with [Options.ResumeFor], since the
// events that follow wait for the handler.
func (a *Attendant) catchUp(ctx context.Context, g *integration.Gap) error {
	if a.opts.ResumeFor <= 0 {
		lasting, passing := a.joinAll(ctx, g.Client, nil)
		return errors.Join(slices.Concat(lasting, passing)...)
	}
	r := a.startResuming()
	a.mtx.Lock()
	maps.Copy(r.skip, a.replaced)
	a.mtx.Unlock()
	go func() {
		defer a.stopResuming(r)
		resuming, cancel := a.whileOpen(ctx)
		defer cancel()
		if r.take(resuming) == nil {
			_ = a.resume(resuming, r, g.Installation) // Logged, try by try.
		}
	}()
	return nil
}

// whileOpen is ctx, which also ends with [Attendant.Close] and
// [Attendant.Leave].
func (a *Attendant) whileOpen(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	unlink := context.AfterFunc(a.open, func() { cancel(errClosed) })
	return ctx, func() {
		unlink()
		cancel(nil)
	}
}

// startResuming starts a resumption.
func (a *Attendant) startResuming() *resumption {
	limit := 1
	if a.opts.ResumeFor > 0 {
		limit = resumeLimit
	}
	r := &resumption{
		until: time.Now().Add(a.opts.ResumeFor),
		slots: make(chan struct{}, limit),
		skip:  map[string]struct{}{},
	}
	a.mtx.Lock()
	defer a.mtx.Unlock()
	a.resumptions[r] = struct{}{}
	return r
}

// stopResuming ends a resumption.
func (a *Attendant) stopResuming(r *resumption) {
	a.mtx.Lock()
	defer a.mtx.Unlock()
	delete(a.resumptions, r)
}

// resume joins the calls of an installation, trying again until it did, or
// until r gives up. It is called with a slot, and gives it back.
func (a *Attendant) resume(ctx context.Context, r *resumption, installation string) error {
	delay := backoff.From(ctx)
	// lasting are the errors of the calls not to try again, and last those
	// of the last try that may pass.
	var lasting, last []error
	for failures := 0; ; failures++ {
		client, err := a.bot.Client(ctx, installation)
		if err != nil {
			r.free()
			return err //nolint:wrapcheck // the SDK's own
		}
		failed, passing := a.joinAll(ctx, client, r)
		r.free()
		lasting = append(lasting, failed...)
		if ctx.Err() != nil && len(passing) > 0 {
			if last == nil {
				last = passing
			}
			return stopped(ctx, lasting, last)
		}
		last = passing
		pause, again := r.pause(passing, delay, failures)
		if a.opts.ResumeFor > 0 {
			logFailed(ctx, client, slices.Concat(failed, passing), pause, again)
		}
		if !again {
			return errors.Join(slices.Concat(lasting, last)...)
		}
		if sleep(ctx, pause) != nil || r.take(ctx) != nil {
			return stopped(ctx, lasting, last)
		}
	}
}

// joinAll joins the calls of an installation this process is not in. It gives
// the errors that last, whose calls r does not join again, and those that may
// pass, in this order. r is nil after a gap in the events, without
// [Options.ResumeFor].
func (a *Attendant) joinAll(
	ctx context.Context,
	client *integration.Client,
	r *resumption,
) ([]error, []error) {
	list, err := client.ListCalls(ctx)
	if err != nil {
		err = fmt.Errorf("failed to list the calls: %w", err)
		if mayPass(err) {
			return nil, []error{err}
		}
		return []error{err}, nil
	}
	var lasting, passing []error
	for _, info := range list {
		err = a.join(ctx, client, info, r)
		switch {
		case err == nil:
		case mayPass(err):
			passing = append(passing, err)
		default:
			lasting = append(lasting, err)
			a.skip(r, info.ID)
		}
	}
	return lasting, passing
}

// skip makes r not join a call.
func (a *Attendant) skip(r *resumption, id string) {
	if r == nil {
		return
	}
	a.mtx.Lock()
	defer a.mtx.Unlock()
	r.skip[id] = struct{}{}
}

// take waits for a slot to ask an installation, or until ctx ends.
func (r *resumption) take(ctx context.Context) error {
	if ctx.Err() != nil {
		return context.Cause(ctx) //nolint:wrapcheck // ctx's own
	}
	select {
	case r.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx) //nolint:wrapcheck // ctx's own
	}
}

// free gives a slot back.
func (r *resumption) free() {
	<-r.slots
}

// pause is how long to wait before asking an installation again, after errors
// that may pass; false to give up. The last try is made when the time ends,
// unless the server asks to wait longer.
func (r *resumption) pause(
	passing []error,
	delay func(failures int) time.Duration,
	failures int,
) (time.Duration, bool) {
	left := time.Until(r.until)
	if len(passing) == 0 || left <= 0 {
		return 0, false
	}
	var asked time.Duration
	for _, err := range passing {
		asked = max(asked, retryAfter(err))
	}
	if asked > left {
		return 0, false
	}
	return max(min(delay(failures), left), asked), true
}

// stopped is the error of an installation when ctx ended before its calls were
// joined.
func stopped(ctx context.Context, lasting, last []error) error {
	return errors.Join(slices.Concat(lasting, last, []error{context.Cause(ctx)})...)
}

// mayPass tells whether to try again after an error of [Attendant.join], or of
// listing the calls. The errors of [Options.Accept] can be anything: only those
// known to pass, or that ask for it, count.
func mayPass(err error) bool {
	if errors.Is(err, integration.ErrRetry) {
		return true
	}
	if errors.Is(err, errAccept) {
		_, api := errors.AsType[*integration.APIError](err)
		_, token := errors.AsType[*integration.TokenError](err)
		_, network := errors.AsType[net.Error](err)
		if !api && !token && !network {
			return false
		}
	}
	return !errors.Is(err, errClosed) && temporary(err)
}

// retryAfter is how long a server asks to wait, in an error.
func retryAfter(err error) time.Duration {
	if apiErr, ok := errors.AsType[*integration.APIError](err); ok {
		return apiErr.RetryAfter
	}
	if tokenErr, ok := errors.AsType[*integration.TokenError](err); ok {
		return tokenErr.RetryAfter
	}
	return 0
}

// logFailed logs a try that failed, if it did.
func logFailed(ctx context.Context, client *integration.Client, errs []error, pause time.Duration, again bool) {
	if len(errs) == 0 {
		return
	}
	reasons := make([]string, len(errs))
	for i, err := range errs {
		reasons[i] = reason(err)
	}
	log := client.Logger().With(slog.String("installation", client.Installation().ID), slog.Any("errors", reasons))
	if again {
		log.WarnContext(ctx, "failed to come back to the calls, trying again", slog.Duration("in", pause))
		return
	}
	log.WarnContext(ctx, "failed to come back to the calls, giving up")
}

// reason sums an error up for the logs. The error itself may tell names: the
// workspace's, in the address of its token endpoint, or what the server or
// [Options.Accept] writes.
func reason(err error) string {
	if apiErr, ok := errors.AsType[*integration.APIError](err); ok {
		return fmt.Sprintf("the server answered %d %s", apiErr.Status, apiErr.Type)
	}
	if tokenErr, ok := errors.AsType[*integration.TokenError](err); ok {
		return fmt.Sprintf("the token endpoint answered %d %s", tokenErr.Status, tokenErr.Code)
	}
	if errors.Is(err, integration.ErrAddressRefused) {
		return integration.ErrAddressRefused.Error()
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno.Error()
	}
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok {
		return dnsErr.Err
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return "no answer in time"
	}
	if errors.Is(err, errAccept) {
		return errAccept.Error()
	}
	return "no readable answer"
}
