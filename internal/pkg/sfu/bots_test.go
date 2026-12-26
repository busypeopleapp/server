package sfu_test

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/pkg/types"
)

// quiet is how long nothing must come to tell that nothing will.
const quiet = 400 * time.Millisecond

// listener is a bot in the test call.
type listener struct {
	*client

	id, user types.IDV7
}

// botToken signs the room token of a presence of a bot.
func (ts *testSFU) botToken(t *testing.T, id, user types.IDV7) string {
	t.Helper()
	return ts.sign(t, roomtoken.Claims{
		User: user, Device: "bot", Bot: id, Kind: "video", ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})
}

// joinBot lets a bot in, which receives.
func (ts *testSFU) joinBot(t *testing.T) (listener, sfu.OutFrame) {
	t.Helper()
	b := listener{id: types.NewIDV7Random(), user: types.NewIDV7Random()}
	var joined sfu.OutFrame
	b.client, joined = ts.join(t, ts.botToken(t, b.id, b.user))
	b.subscribe()
	return b, joined
}

// tellBot tells the SFU what changed of a bot.
func (ts *testSFU) tellBot(t *testing.T, bot types.IDV7, notify string, answers ...callcontrol.BotAnswer) {
	t.Helper()
	ts.api.tell(t, callcontrol.TypeBotChanged, callcontrol.BotChanged{
		Call: ts.call, Bot: bot, Answers: answers, Notify: notify,
	})
}

// person joins the call and speaks.
func (ts *testSFU) person(t *testing.T, user types.IDV7, device string, kinds ...webrtc.RTPCodecType) *client {
	t.Helper()
	c, _ := ts.join(t, ts.token(t, user, device, "video", time.Now().Add(time.Hour)))
	if len(kinds) > 0 {
		require.Equal(t, sfu.FramePublishAnswer, c.publish(kinds...).Type)
	}
	return c
}

// refuse sends a refusal of a person's audio to a bot.
func (c *client) refuse(id int, bot types.IDV7, number int64) {
	c.t.Helper()
	c.send(map[string]any{"type": sfu.FrameRefuseAudio, "id": id, "bot": bot, "answer_number": number})
}

// track waits for a track the client receives.
func (c *client) track() *webrtc.TrackRemote {
	c.t.Helper()
	select {
	case track := <-c.tracks:
		return track
	case <-time.After(waitFor):
		require.FailNow(c.t, "no track")
		return nil
	}
}

// noTrack checks that no track comes for a while.
func (c *client) noTrack() {
	c.t.Helper()
	select {
	case track := <-c.tracks:
		require.FailNow(c.t, "a track came: "+track.StreamID()+" "+track.ID())
	case <-time.After(quiet):
	}
}

// falls checks that a track stops: it ends, or nothing comes any more.
func falls(t *testing.T, track *webrtc.TrackRemote) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for time.Now().Before(deadline) {
		require.NoError(t, track.SetReadDeadline(time.Now().Add(quiet)))
		if _, _, err := track.ReadRTP(); err != nil {
			return
		}
	}
	require.FailNow(t, "the media goes on")
}

func accepted(user types.IDV7, number int64) callcontrol.BotAnswer {
	return callcontrol.BotAnswer{User: user, Number: number, Accepted: true}
}

func TestSFU_BotHearsOnlyWhoAccepted(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice, bob, guest := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	a := ts.person(t, alice, "phone", webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo)
	ts.person(t, bob, "laptop", webrtc.RTPCodecTypeAudio)
	guestToken := func() string {
		return ts.sign(t, roomtoken.Claims{
			User: guest, Device: "web", Kind: "video", Guest: true, IssuedAt: time.Now().UnixMilli(),
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		})
	}
	g, _ := ts.join(t, guestToken())
	require.Equal(t, sfu.FramePublishAnswer, g.publish(webrtc.RTPCodecTypeAudio).Type)

	b, joined := ts.joinBot(t)
	for _, p := range joined.Participants {
		assert.NotEqual(t, b.user, p.User)
		for _, tr := range p.Tracks {
			assert.Equal(t, sfu.SourceAudio, tr.Source, "a bot knows of no video")
		}
	}
	state := received(t, ts.api.bots)
	assert.Equal(t, b.id, state.Bot)
	assert.True(t, state.Connected)
	b.noTrack()
	b.none(sfu.FrameSpeaking, quiet)

	// Bob refused, nobody else answered but Alice: hers alone, and no video.
	ts.tellBot(t, b.id, callcontrol.NotifyRoom, accepted(alice, 1), callcontrol.BotAnswer{User: bob, Number: 1})
	assert.Equal(t, b.id, a.expect(sfu.FrameBotsChanged).Bot)
	audio := b.track()
	assert.Equal(t, alice.String()+"/phone", audio.StreamID())
	assert.Equal(t, webrtc.RTPCodecTypeAudio, audio.Kind())
	hears(t, audio)
	b.noTrack()

	// The guest is told apart from a member with the same id.
	ts.tellBot(t, b.id, "", accepted(guest, 1))
	b.noTrack()
	ts.tellBot(t, b.id, "", callcontrol.BotAnswer{User: guest, Guest: true, Number: 1, Accepted: true})
	guestAudio := b.track()
	hears(t, guestAudio)

	// The guest withdraws, then comes back: still not heard.
	ts.tellBot(t, b.id, "", callcontrol.BotAnswer{User: guest, Guest: true, Number: 2})
	falls(t, guestAudio)
	g.send(map[string]any{"type": sfu.FrameLeave})
	assert.Equal(t, guest, a.expect(sfu.FrameParticipantLeft).User)
	g, _ = ts.join(t, guestToken())
	require.Equal(t, sfu.FramePublishAnswer, g.publish(webrtc.RTPCodecTypeAudio).Type)
	b.noTrack()

	// Another device of Alice's follows her answer, one of Bob's his.
	ts.person(t, alice, "tablet", webrtc.RTPCodecTypeAudio)
	assert.Equal(t, alice.String()+"/tablet", b.track().StreamID())
	ts.person(t, bob, "phone", webrtc.RTPCodecTypeAudio)
	b.noTrack()

	// An answer that comes late changes nothing, a withdrawal cuts.
	ts.tellBot(t, b.id, "", callcontrol.BotAnswer{User: alice, Number: 0})
	hears(t, audio)
	ts.tellBot(t, b.id, "", callcontrol.BotAnswer{User: alice, Number: 2})
	falls(t, audio)
	ts.tellBot(t, b.id, "", accepted(alice, 1))
	b.noTrack()

	// Nobody in the room took the bot for a participant.
	a.none(sfu.FrameParticipantLeft, 0)
	for _, f := range a.stash {
		assert.NotEqual(t, b.user, f.User)
	}
}

func TestSFU_RefuseAudio(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	a := ts.person(t, alice, "phone", webrtc.RTPCodecTypeAudio)
	other := ts.person(t, alice, "tablet", webrtc.RTPCodecTypeAudio)
	c := ts.person(t, bob, "laptop", webrtc.RTPCodecTypeAudio)
	b, _ := ts.joinBot(t)
	ts.tellBot(t, b.id, "", accepted(alice, 5), accepted(bob, 1))
	tracks := map[string]*webrtc.TrackRemote{}
	for range 3 {
		track := b.track()
		tracks[track.StreamID()] = track
	}

	// The app knows an older answer: the SFU's number counts, for all the
	// devices of the person.
	a.refuse(12, b.id, 3)
	f := a.expect(sfu.FrameAudioRefused)
	assert.Equal(t, int64(12), *f.Re)
	assert.Equal(t, b.id, f.Bot)
	assert.Equal(t, int64(5), *f.AnswerNumber)
	falls(t, tracks[alice.String()+"/phone"])
	falls(t, tracks[alice.String()+"/tablet"])
	hears(t, tracks[bob.String()+"/laptop"])
	assert.Equal(t, callcontrol.AudioRefused{
		Workspace: ts.workspace, Call: ts.call, Bot: b.id, User: alice, Number: 5,
	}, received(t, ts.api.refusals))
	// The API is connected: it tells the others once it recorded it.
	c.none(sfu.FrameBotsChanged, quiet)

	// Again: harmless, and not reported twice.
	a.refuse(13, b.id, 5)
	assert.Equal(t, int64(5), *a.expect(sfu.FrameAudioRefused).AnswerNumber)
	assert.Empty(t, ts.api.refusals)

	// What was accepted before does not undo it; a newer answer does.
	ts.tellBot(t, b.id, "", accepted(alice, 5))
	b.noTrack()
	ts.tellBot(t, b.id, callcontrol.NotifyPerson, accepted(alice, 6))
	b.track()
	b.track()
	other.expect(sfu.FrameBotsChanged)
	c.none(sfu.FrameBotsChanged, quiet)
}

func TestSFU_RefuseUnknownBot(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a := ts.person(t, alice, "phone", webrtc.RTPCodecTypeAudio)
	b := listener{id: types.NewIDV7Random(), user: types.NewIDV7Random()}
	a.refuse(1, b.id, 2)
	f := a.expect(sfu.FrameError)
	assert.Equal(t, sfu.ErrorUnknownBot, f.Code)
	assert.Equal(t, int64(1), *f.Re)
	assert.Equal(t, int64(2), received(t, ts.api.refusals).Number)

	// It holds when the bot comes.
	b.client, _ = ts.join(t, ts.botToken(t, b.id, b.user))
	b.subscribe()
	ts.tellBot(t, b.id, "", accepted(alice, 2))
	b.noTrack()

	// A person cannot make the SFU remember any number of them.
	for n := range 20 {
		a.refuse(100+n, types.NewIDV7Random(), 0)
		a.expect(sfu.FrameError)
	}
	assert.Less(t, len(ts.api.refusals), 10)
	a.refuse(200, b.id, 0)
	a.expect(sfu.FrameAudioRefused)
}

func TestSFU_RefuseAudioWhileCut(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()
	a := ts.person(t, alice, "phone", webrtc.RTPCodecTypeAudio)
	c := ts.person(t, bob, "laptop")
	b, _ := ts.joinBot(t)
	ts.tellBot(t, b.id, "", accepted(alice, 1))
	audio := b.track()
	hears(t, audio)

	ts.api.cut()
	require.Eventually(t, func() bool { return len(ts.api.hellos) == 0 }, waitFor, time.Millisecond)
	time.Sleep(50 * time.Millisecond) // the SFU sees the cut
	a.refuse(1, b.id, 1)
	a.expect(sfu.FrameAudioRefused)
	falls(t, audio)
	assert.Equal(t, b.id, c.expect(sfu.FrameBotsChanged).Bot, "the API cannot tell")

	// The API comes back with what it had: the refusal holds, and is told.
	ts.api.restore(func(w *callcontrol.Welcome) {
		w.Bots = []callcontrol.BotChanged{{
			Call: ts.call, Bot: b.id, Answers: []callcontrol.BotAnswer{accepted(alice, 1)},
		}}
	})
	assert.Equal(t, int64(1), received(t, ts.api.refusals).Number)
	b.noTrack()
}

func TestSFU_RefusalOutlivesTheRoom(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	b := listener{id: types.NewIDV7Random(), user: types.NewIDV7Random()}
	a := ts.person(t, alice, "phone")
	a.refuse(1, b.id, 1)
	a.expect(sfu.FrameError)
	a.send(map[string]any{"type": sfu.FrameLeave})
	assert.Equal(t, callcontrol.TypeRoomOpened, received(t, ts.api.rooms))
	assert.Equal(t, callcontrol.TypeRoomClosed, received(t, ts.api.rooms))

	ts.person(t, alice, "phone", webrtc.RTPCodecTypeAudio)
	b.client, _ = ts.join(t, ts.botToken(t, b.id, b.user))
	b.subscribe()
	ts.tellBot(t, b.id, "", accepted(alice, 1))
	b.noTrack()
}

func TestSFU_BotLeaves(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	alice := types.NewIDV7Random()
	a := ts.person(t, alice, "phone", webrtc.RTPCodecTypeAudio)
	b, _ := ts.joinBot(t)
	ts.api.tell(t, callcontrol.TypeBotChanged, callcontrol.BotChanged{
		Call: ts.call, Bot: b.id, Left: "removed", Notify: callcontrol.NotifyRoom,
	})
	assert.Equal(t, sfu.CloseRemoved, b.closeCode())
	f := a.expect(sfu.FrameBotsChanged)
	assert.Equal(t, ts.call, f.Call)
	assert.Equal(t, b.id, f.Bot)
	assert.Equal(t, "removed", f.Reason)
	a.none(sfu.FrameParticipantLeft, quiet)

	// Its token opens the room no more.
	again := ts.dial(t)
	again.send(map[string]any{"type": sfu.FrameJoin, "token": ts.botToken(t, b.id, b.user)})
	assert.Equal(t, sfu.CloseRemoved, again.closeCode())
	a.refuse(1, b.id, 0)
	assert.Equal(t, sfu.ErrorUnknownBot, a.expect(sfu.FrameError).Code)
}

func TestSFU_BotsAreNotPeople(t *testing.T) {
	t.Parallel()
	ts := getInstance(t)
	// It may come before anyone.
	b, _ := ts.joinBot(t)
	assert.True(t, received(t, ts.api.bots).Connected)
	limited := func(user types.IDV7) string {
		return ts.sign(t, roomtoken.Claims{
			User: user, Device: "phone", Kind: "video", MaxPeople: 1, ExpiresAt: time.Now().Add(time.Hour).Unix(),
		})
	}
	a, joined := ts.join(t, limited(types.NewIDV7Random()))
	assert.Empty(t, joined.Participants)
	full := ts.dial(t)
	full.send(map[string]any{"type": sfu.FrameJoin, "token": limited(types.NewIDV7Random())})
	assert.Equal(t, sfu.CloseCallFull, full.closeCode())

	// It only listens.
	b.send(map[string]any{"type": sfu.FramePublishOffer, "id": 4, "sdp": "v=0"})
	assert.Equal(t, sfu.ErrorKindNotAllowed, b.expect(sfu.FrameError).Code)
	b.send(map[string]any{"type": sfu.FrameMute, "source": "audio", "muted": true})
	a.none(sfu.FrameMuted, quiet)

	// Cut, it may come back, and the API knows where it stands.
	_ = b.conn.NetConn().Close()
	assert.False(t, received(t, ts.api.bots).Connected)
	b.client, _ = ts.join(t, ts.botToken(t, b.id, b.user))
	assert.True(t, received(t, ts.api.bots).Connected)
	assert.Empty(t, ts.api.lost, "it is no device of the call")

	// Alone, it does not keep the room.
	a.send(map[string]any{"type": sfu.FrameLeave})
	assert.Equal(t, sfu.CloseCallEnded, b.closeCode())
}
