package call_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
)

// accepting are the options of a bot that chooses its calls.
func accepting(
	accept func(ctx context.Context, client *integration.Client, info integration.CallInfo) (call.Decision, error),
) call.Options {
	opts := texts
	opts.Accept = accept
	return opts
}

// inCall is the function of a bot that stays in its calls.
func inCall(_ context.Context, c *call.Call) { <-c.Done() }

// neverIn is the function of a bot that must join no call.
func neverIn(t *testing.T) func(context.Context, *call.Call) {
	t.Helper()
	return func(context.Context, *call.Call) { t.Error("the bot's function ran") }
}

// refused tells the bot refused the invitation, and never asked to join.
func (w *world) refused(id string) bool {
	w.t.Helper()
	_, refused := w.fake.CallRefused(id)
	return refused && len(w.fake.CallJoins(id)) == 0
}

// invited tells the bot may still join.
func (w *world) invited(id string) bool {
	w.t.Helper()
	info, err := w.client().GetCall(w.t.Context(), id)
	return err == nil && info.State == integration.CallInvited
}

// webhook makes a bot over the same installation, which gets its events by
// webhook. The world's bot, which streams, must handle none.
func (w *world) webhook(opts call.Options, fn func(context.Context, *call.Call)) *call.Attendant {
	w.t.Helper()
	bot := w.newBot(w.bot.Store())
	a := call.Attend(bot, opts, fn)
	w.t.Cleanup(a.Close)
	srv := httptest.NewServer(bot.WebhookHandler())
	w.t.Cleanup(srv.Close)
	w.fake.SetWebhook(w.in.ID, srv.URL)
	return a
}

func TestAccepted(t *testing.T) {
	t.Parallel()
	asked := make(chan integration.CallInfo, 1)
	w := newWorld(t, func(w *world) {
		call.Attend(w.bot, accepting(
			func(_ context.Context, client *integration.Client, info integration.CallInfo) (call.Decision, error) {
				if client.Installation().ID != w.in.ID || len(w.fake.CallJoins(info.ID)) != 0 {
					t.Error("asked for another installation, or after joining")
				}
				asked <- info
				return call.Decision{Join: true}, nil
			}), inCall)
	})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(id) })
	if info := <-asked; info.ID != id || info.Chat.Name != "general" || info.InvitedBy.User != w.alice ||
		info.State != integration.CallInvited {
		t.Errorf("asked about %+v", info)
	}
}

func TestRefused(t *testing.T) {
	t.Parallel()
	for name, reason := range map[string]map[string]string{
		"without a reason": nil,
		"with a reason":    {"en_US": "Not set up yet.", "fr_FR": "Pas encore configuré."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var a *call.Attendant
			w := newWorld(t, func(w *world) {
				a = call.Attend(w.bot, accepting(
					func(context.Context, *integration.Client, integration.CallInfo) (call.Decision, error) {
						return call.Decision{Reason: reason}, nil
					}), neverIn(t))
			})
			id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
			eventually(t, "the refusal", func() bool { return w.refused(id) })
			if told, _ := w.fake.CallRefused(id); !maps.Equal(told, reason) {
				t.Errorf("who invited the bot is told %v", told)
			}
			a.Close() // Waits for nothing.
			if len(a.Calls()) != 0 {
				t.Error("the call is kept")
			}
			w.mtx.Lock()
			defer w.mtx.Unlock()
			if len(w.errors) != 0 {
				t.Errorf("refusing is an error: %v", w.errors)
			}
		})
	}
}

func TestRefusedWithABadReason(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	a := call.Attend(w.newBot(w.bot.Store()), accepting(
		func(context.Context, *integration.Client, integration.CallInfo) (call.Decision, error) {
			return call.Decision{Reason: map[string]string{"fr_FR": "Non."}}, nil
		}), neverIn(t))
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	if err := a.Resume(t.Context()); err == nil || !w.invited(id) {
		t.Errorf("Resume answered %v, still invited: %v", err, w.invited(id))
	}
}

func TestAcceptFailsThenAccepts(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	errDown := errors.New("the settings are down")
	var asked atomic.Int32
	w.webhook(accepting(func(context.Context, *integration.Client, integration.CallInfo) (call.Decision, error) {
		if asked.Add(1) == 1 {
			return call.Decision{Join: true}, fmt.Errorf("%w: %w", errDown, integration.ErrRetry)
		}
		return call.Decision{Join: true}, nil
	}), inCall)
	id, payload := w.fake.InviteToCall(w.in.ID, w.alice, nil)

	if status, err := w.fake.Deliver(t.Context(), w.in.ID, payload); status != http.StatusServiceUnavailable {
		t.Fatalf("the first delivery answered %d, %v", status, err)
	}
	if !w.failed(errDown) || !w.invited(id) {
		t.Fatal("the error is not told, or the invitation is over")
	}
	if status, err := w.fake.Deliver(t.Context(), w.in.ID, payload); status != http.StatusOK {
		t.Fatalf("the second delivery answered %d, %v", status, err)
	}
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(id) })
}

func TestAcceptOnResume(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	first := call.Attend(w.newBot(w.bot.Store()), texts, inCall)
	in, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	if err := first.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(in) })
	first.Close()

	// The next process refuses the call it was in, and an invitation; it
	// cannot tell for a third one.
	refusing, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	unknown, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	errDown := errors.New("the settings are down")
	var mtx sync.Mutex
	states := map[string]string{}
	second := call.Attend(w.newBot(w.bot.Store()), accepting(
		func(_ context.Context, _ *integration.Client, info integration.CallInfo) (call.Decision, error) {
			mtx.Lock()
			defer mtx.Unlock()
			states[info.ID] = info.State
			if info.ID == unknown {
				return call.Decision{}, errDown
			}
			return call.Decision{}, nil
		}), neverIn(t))
	if err := second.Resume(t.Context()); !errors.Is(err, errDown) {
		t.Errorf("Resume answered %v", err)
	}
	if w.fake.InCall(in) || !w.refused(refusing) || !w.invited(unknown) {
		t.Errorf("in the call: %v, refused: %v, still invited: %v",
			w.fake.InCall(in), w.refused(refusing), w.invited(unknown))
	}
	if len(states) != 3 || states[in] == integration.CallInvited || states[refusing] != integration.CallInvited {
		t.Errorf("asked about %v", states)
	}
	if len(second.Calls()) != 0 {
		t.Error("a call is kept")
	}
}

func TestAcceptOnceAtATime(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	var asked atomic.Int32
	answer := make(chan struct{})
	a := w.webhook(accepting(func(context.Context, *integration.Client, integration.CallInfo) (call.Decision, error) {
		asked.Add(1)
		<-answer
		return call.Decision{Join: true}, nil
	}), inCall)
	id, payload := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = w.fake.Deliver(t.Context(), w.in.ID, payload) })
	eventually(t, "the bot asked", func() bool { return asked.Load() == 1 })
	// The same invitation again, and a Resume that finds it.
	if status, err := w.fake.Deliver(t.Context(), w.in.ID, payload); status != http.StatusOK {
		t.Errorf("the second delivery answered %d, %v", status, err)
	}
	if err := a.Resume(t.Context()); err != nil {
		t.Error(err)
	}
	close(answer)
	wg.Wait()
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(id) })
	if asked.Load() != 1 || len(w.fake.CallJoins(id)) != 1 {
		t.Errorf("asked %d times, joined %d times", asked.Load(), len(w.fake.CallJoins(id)))
	}
}

func TestStopWhileAccepting(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(ctx context.Context, a *call.Attendant) error{
		"Close": func(_ context.Context, a *call.Attendant) error { a.Close(); return nil },
		"Leave": func(ctx context.Context, a *call.Attendant) error { return a.Leave(ctx) },
	} {
		for _, accepted := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, then %v", name, accepted), func(t *testing.T) {
				t.Parallel()
				stopWhileAccepting(t, stop, accepted)
			})
		}
	}
}

func TestJoinIgnoresAccept(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	c, err := call.Join(t.Context(), w.client(), id, accepting(
		func(context.Context, *integration.Client, integration.CallInfo) (call.Decision, error) {
			t.Error("asked")
			return call.Decision{}, nil
		}))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Leave(t.Context()); err != nil {
		t.Error(err)
	}
}

// stopWhileAccepting stops an attendant while its Accept runs: it must not wait
// for the answer, nor act on it.
func stopWhileAccepting(t *testing.T, stop func(context.Context, *call.Attendant) error, accepted bool) {
	t.Helper()
	w := newWorld(t, func(*world) {})
	asking, ended, answer := make(chan struct{}), make(chan struct{}), make(chan struct{})
	a := call.Attend(w.newBot(w.bot.Store()), accepting(
		func(ctx context.Context, _ *integration.Client, _ integration.CallInfo) (call.Decision, error) {
			close(asking)
			<-ctx.Done()
			close(ended)
			<-answer // Takes its time all the same.
			return call.Decision{Join: accepted}, nil
		}), neverIn(t))
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	resumed := make(chan error, 1)
	go func() { resumed <- a.Resume(context.WithoutCancel(t.Context())) }()
	<-asking

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- stop(ctx, a) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it waits for Accept")
	}
	<-ended
	close(answer)
	if err := <-resumed; err == nil {
		t.Error("Resume tells nothing")
	}
	if !w.invited(id) || len(w.fake.CallJoins(id)) != 0 || len(a.Calls()) != 0 {
		t.Error("the call is joined or refused")
	}
}
