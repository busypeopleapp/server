package call_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/pion/webrtc/v4/pkg/media/oggreader"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/call"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// checkContinuous checks that the frames follow each other from the first,
// and gives where they end.
func checkContinuous(t *testing.T, frames []call.Frame) time.Duration {
	t.Helper()
	if len(frames) == 0 {
		t.Fatal("no frame")
	}
	to := frames[0].At
	for i, f := range frames {
		if off := (f.At - to).Abs(); off > time.Microsecond {
			t.Fatalf("frame %d at %s, expected %s", i, f.At, to)
		}
		to = f.At + f.Duration
	}
	return to
}

func TestAttend(t *testing.T) {
	t.Parallel()
	h, over := newHeard(), make(chan error, 1)
	answers := make(chan integration.CallParticipant, 10)
	opts := texts
	opts.OnAnswer = func(_ *call.Call, p integration.CallParticipant) { answers <- p }
	var a *call.Attendant
	w := newWorld(t, func(w *world) {
		a = call.Attend(w.bot, opts, func(_ context.Context, c *call.Call) {
			h.listen(c)
			over <- c.Wait()
		})
	})

	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, map[string]any{
		"kind": "event", "chat": nil, "event": map[string]any{"id": integrationtest.NewID(), "title": "Weekly"},
	})
	eventually(t, "the bot in the call", func() bool { return w.media.Connected(id) })
	joins := w.fake.CallJoins(id)
	if joins[0].Reason["en_US"] != texts.Reason["en_US"] || joins[0].PrivacyURL["en_US"] == "" ||
		joins[0].Device != call.DefaultDevice {
		t.Errorf("joined with %+v", joins[0])
	}
	c := a.Calls()[0]
	if info := c.Info(); info.Event.Title != "Weekly" || info.InvitedBy.Name != "Alice Martin" ||
		info.Participants[0].Answer != integration.AnswerNone {
		t.Errorf("unexpected call %+v", info)
	}

	// Alice and a guest accept, Bob refuses: only the first two are heard.
	guest := integrationtest.NewID()
	stops := []func(){
		talk(w.media.Speak(id, w.alice, "laptop"), 1), talk(w.media.Speak(id, w.bob, "laptop"), 2),
		talk(w.media.Speak(id, guest, "phone"), 3),
	}
	w.fake.AnswerCall(id, w.bob, "refused")
	w.fake.AnswerCall(id, w.alice, "accepted")
	w.fake.AnswerCall(id, guest, "accepted")
	for _, want := range []string{integration.AnswerRefused, integration.AnswerAccepted, integration.AnswerAccepted} {
		if p := <-answers; p.Answer != want {
			t.Errorf("answer %+v, want %s", p, want)
		}
	}
	eventually(t, "both voices", func() bool {
		return len(h.words("Alice Martin/laptop")) > 10 && len(h.words("Guest/phone")) > 10
	})
	for _, stop := range stops {
		stop()
	}

	w.fake.EndCall(id, "initiator")
	if err := <-over; err != nil {
		t.Errorf("the call ended with %v", err)
	}
	if len(h.frames) != 2 || h.guests["Alice Martin/laptop"] || !h.guests["Guest/phone"] {
		t.Errorf("heard %v", h.guests)
	}
	var ends []time.Duration
	for _, frames := range h.frames {
		ends = append(ends, checkContinuous(t, frames))
	}
	if off := (ends[0] - ends[1]).Abs(); off > 50*time.Millisecond {
		t.Errorf("the speakers end %s apart", off)
	}
	if bytes.ContainsAny(h.words("Alice Martin/laptop"), "\x02\x03") {
		t.Error("the voices are mixed")
	}
	eventually(t, "the call forgotten", func() bool { return len(a.Calls()) == 0 })
}

func TestReconnectAndWithdraw(t *testing.T) {
	t.Parallel()
	h, over := newHeard(), make(chan error, 1)
	w := newWorld(t, func(w *world) {
		call.Attend(w.bot, texts, func(_ context.Context, c *call.Call) {
			h.listen(c)
			over <- c.Err()
		})
	})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	voice := w.media.Speak(id, w.alice, "laptop")
	w.fake.AnswerCall(id, w.alice, "accepted")
	const key = "Alice Martin/laptop"
	hears := func(n byte) {
		t.Helper()
		stop := talk(voice, n)
		defer stop()
		eventually(t, "her voice", func() bool { return bytes.IndexByte(h.words(key), n) >= 0 })
	}
	hears(1)

	// The connection is lost: it comes back by itself, without the texts.
	eventually(t, "the bot connected", func() bool { return w.media.Connected(id) })
	w.media.Drop(id)
	eventually(t, "the bot joining again", func() bool { return len(w.fake.CallJoins(id)) == 2 })
	if j := w.fake.CallJoins(id)[1]; j.Reason != nil || j.PrivacyURL != nil || j.Device != call.DefaultDevice {
		t.Errorf("joined again with %+v", j)
	}
	hears(2)

	// She changes her mind, twice: nothing of what she says in between.
	w.fake.AnswerCall(id, w.alice, "refused")
	time.Sleep(200 * time.Millisecond)
	stop := talk(voice, 3)
	time.Sleep(300 * time.Millisecond)
	stop()
	w.fake.AnswerCall(id, w.alice, "accepted")
	hears(4)

	w.fake.RemoveFromCall(id, "removed")
	if err := <-over; !errors.Is(err, call.ErrRemoved) {
		t.Errorf("the call ended with %v", err)
	}
	checkContinuous(t, h.frames[key])
	if words := h.words(key); len(h.frames) != 1 || bytes.IndexByte(words, 3) >= 0 {
		t.Errorf("heard %v", words)
	}
}

func TestLostPacketsAndPauses(t *testing.T) {
	t.Parallel()
	h, over := newHeard(), make(chan error, 1)
	w := newWorld(t, func(w *world) {
		call.Attend(w.bot, texts, func(_ context.Context, c *call.Call) {
			h.listen(c)
			over <- c.Err()
		})
	})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	voice := w.media.Speak(id, w.alice, "laptop")
	w.fake.AnswerCall(id, w.alice, "accepted")
	const key = "Alice Martin/laptop"
	stop := talk(voice, 1)
	eventually(t, "her voice", func() bool { return len(h.words(key)) > 0 })
	stop()
	voice.Play(say(2))
	voice.Lose(3)
	voice.Send(nil) // Padding.
	voice.Play(say(3))
	voice.Pause(500 * time.Millisecond)
	voice.Play(say(4))
	eventually(t, "her last word", func() bool { return bytes.IndexByte(h.words(key), 4) >= 0 })
	w.fake.EndCall(id, "empty")
	if err := <-over; err != nil {
		t.Fatal(err)
	}
	checkContinuous(t, h.frames[key])
	at := func(n byte) time.Duration {
		i := slices.IndexFunc(h.frames[key], func(f call.Frame) bool { return !f.Silence && f.Opus[1] == n })
		if i < 0 {
			t.Fatalf("%d was not heard", n)
		}
		return h.frames[key][i].At
	}
	if d := at(3) - at(2); d < 60*time.Millisecond || d > 140*time.Millisecond {
		t.Errorf("%s between the packets around the loss", d)
	}
	if d := at(4) - at(3); d < 480*time.Millisecond || d > 620*time.Millisecond {
		t.Errorf("%s between the packets around the pause", d)
	}
}

func TestRenewal(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(w *world) {
		w.media.SetTokenLifetime(2 * time.Second)
		call.Attend(w.bot, texts, func(_ context.Context, c *call.Call) { <-c.Done() })
	})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	eventually(t, "the bot connected", func() bool { return w.media.Connected(id) })
	w.media.SetTokenLifetime(time.Hour)
	eventually(t, "the renewal", func() bool { return w.media.Refreshed() == 1 })
	time.Sleep(1500 * time.Millisecond) // Past the end of the first access.
	if !w.media.Connected(id) || len(w.fake.CallJoins(id)) != 2 {
		t.Errorf("connected %v, after %d joins", w.media.Connected(id), len(w.fake.CallJoins(id)))
	}
}

func TestResume(t *testing.T) {
	t.Parallel()
	var first *call.Attendant
	w := newWorld(t, func(w *world) {
		first = call.Attend(w.bot, texts, func(_ context.Context, c *call.Call) { <-c.Done() })
	})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	eventually(t, "the bot connected", func() bool { return w.media.Connected(id) })

	// The process stops, without leaving the call. The next one, a newer
	// version with other texts, comes back to it.
	first.Close()
	if !w.fake.InCall(id) || len(first.Calls()) != 0 {
		t.Fatal("the bot left the call")
	}
	bot := w.newBot(w.bot.Store())
	opts := texts
	opts.Reason = map[string]string{"en_US": "I record and transcribe this call."}
	over := make(chan error, 1)
	second := call.Attend(bot, opts, func(_ context.Context, c *call.Call) { over <- c.Wait() })
	for range 2 { // The second time, it is in the call already.
		if err := second.Resume(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the bot connected again", func() bool { return w.media.Connected(id) })
	if err := second.Leave(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-over; err != nil || w.fake.InCall(id) {
		t.Errorf("the call ended with %v, the bot still in it: %v", err, w.fake.InCall(id))
	}
}

func TestReplaced(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	first, err := call.Join(t.Context(), w.client(), id, texts)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the bot connected", func() bool { return w.media.Connected(id) })
	second, err := call.Join(t.Context(), w.client(), id, texts)
	if err != nil {
		t.Fatal(err)
	}
	if err = first.Wait(); !errors.Is(err, call.ErrReplaced) {
		t.Errorf("the first ended with %v", err)
	}
	if err = second.Leave(t.Context()); err != nil {
		t.Error(err)
	}
	if second.Err() != nil {
		t.Errorf("the second ended with %v", second.Err())
	}
}

func TestTooLate(t *testing.T) {
	t.Parallel()
	var id string
	w := newWorld(t, func(w *world) {
		id, _ = w.fake.InviteToCall(w.in.ID, w.alice, nil) // Before the bot listens.
		w.fake.ExpireInvitation(id)
		call.Attend(w.bot, texts, func(context.Context, *call.Call) { t.Error("joined") })
	})
	if _, err := call.Join(t.Context(), w.client(), id, texts); !errors.Is(err, integration.ErrInvitationExpired) {
		t.Errorf("Join answered %v", err)
	}
	// Invited too late to join: the bot's error handler is told.
	id, _ = w.fake.InviteToCall(w.in.ID, w.alice, nil)
	w.fake.ExpireInvitation(id)
	eventually(t, "the refusal", func() bool { return w.failed(integration.ErrInvitationExpired) })
}

func TestEndedWhileAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t, func(*world) {})
	id, _ := w.fake.InviteToCall(w.in.ID, w.alice, nil)
	c, err := call.Join(t.Context(), w.client(), id, texts)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the bot connected", func() bool { return w.media.Connected(id) })
	w.fake.SetCallMedia(nil) // The end does not reach the socket.
	w.fake.EndCall(id, "empty")
	w.media.Drop(id)
	if err = c.Wait(); err != nil {
		t.Errorf("the call ended with %v", err)
	}
}

func TestOgg(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	o, err := call.NewOggWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range []call.Frame{
		{At: 100 * time.Millisecond, Duration: 20 * time.Millisecond, Opus: say(1)},
		{At: 120 * time.Millisecond, Duration: 20 * time.Millisecond, Opus: say(2)},
	} {
		if err = o.WriteFrame(f); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	r, _, err := oggreader.NewWith(&buf)
	if err != nil {
		t.Fatal(err)
	}
	var packets [][]byte
	var last uint64
	for {
		page, header, errPage := r.ParseNextPage()
		if errors.Is(errPage, io.EOF) {
			break
		}
		if errPage != nil {
			t.Fatal(errPage)
		}
		if !bytes.HasPrefix(page, []byte("OpusTags")) {
			packets, last = append(packets, page), header.GranulePosition
		}
	}
	if len(packets) != 7 || !bytes.Equal(packets[5], say(1)) || !bytes.Equal(packets[6], say(2)) || last < 7*960 {
		t.Errorf("wrote %x, up to sample %d", packets, last)
	}
}
