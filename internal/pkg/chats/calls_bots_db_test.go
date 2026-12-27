package chats_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

// botCalls runs calls with bots on real SQL, and keeps what is published.
type botCalls struct {
	*chats.Instance

	m       *mocks
	tx      pgx.Tx
	ws      types.IDV7
	channel types.IDV7
	// ada starts the calls, bob joins them, cleo is a guest.
	ada, bob, cleo types.IDV7
	// minutes and other are bots that join calls, while `off` is false.
	minutes, other types.IDV7
	off            bool
	calendar       types.IDV7
	live           []*messages.ChatEvent
	sfu            []callcontrol.BotChanged
	told           []integrationevents.Change
	notified       []notifications.NotifyParams
}

var (
	reason = integrations.LocalizedText{"en_US": "I write the minutes.", "fr_FR": "J'écris le compte rendu."}
	terms  = integrations.LocalizedText{"en_US": "https://bot.example.com/privacy"}
)

func newBotCalls(t *testing.T) *botCalls {
	t.Helper()
	tx := testhelpers.RealDBTx(t, "20261226150008_add_bots_to_calls.sql")
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	f := &botCalls{
		Instance: i, m: m, tx: tx, ws: types.NewIDV7Random(), channel: types.NewIDV7Random(),
		ada: types.NewIDV7Random(), bob: types.NewIDV7Random(), cleo: types.NewIDV7Random(),
		minutes: types.NewIDV7Random(), other: types.NewIDV7Random(), calendar: types.NewIDV7Random(),
	}
	f.exec(t, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, f.ws, f.ws.String())
	f.exec(t, `INSERT INTO chats (id, workspace, kind, visibility, name, description)
		VALUES ($1, $2, 'channel', 'closed', 'design', 'All about it')`, f.channel, f.ws)
	names := map[types.IDV7]string{f.ada: "Ada", f.bob: "Bob"}
	for id, name := range names {
		f.addUser(t, id, "person")
		f.exec(t, `INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, f.ws, f.channel, id)
		u := usersMocks.NewUser(t)
		u.On("Bot").Return(false).Maybe()
		u.EXPECT().GetNames(mock.Anything, mock.Anything).Return(users.Names{NickName: &name}, nil).Maybe()
		m.users.On("Get", mock.Anything, id).Return(u, nil).Maybe()
	}
	bots := map[types.IDV7]integrations.Integration{}
	for id, name := range map[types.IDV7]string{f.minutes: "Minutes", f.other: "Other"} {
		in := types.NewIDV7Random()
		f.addUser(t, id, "bot")
		f.exec(t, `INSERT INTO integrations (id, workspace, bot, manifest_url, handle, manifest, manifest_digest,
			logo_hash) VALUES ($1, $2, $3, $4, $5, $6, 'x', 'abc')`, in, f.ws, id, "https://"+name+".example.com",
			strings.ToLower(name), `{"name": "`+name+`"}`)
		bots[id] = integrations.Integration{ID: in, Bot: id}
		u := usersMocks.NewUser(t)
		u.On("Bot").Return(true).Maybe()
		m.users.On("Get", mock.Anything, id).Return(u, nil).Maybe()
	}
	f.exec(t, `INSERT INTO guests (workspace, id, email) VALUES ($1, $2, 'cleo@example.com')`, f.ws, f.cleo)
	f.exec(t, `INSERT INTO calendars (workspace, id, kind, owner, name, visibility)
		VALUES ($1, $2, 'personal', $3, 'Work', 'public')`, f.ws, f.calendar, f.ada)
	placeCalls(t, m, tx)
	m.integrations.ExpectedCalls = nil
	f.expect(t, bots)
	return f
}

// expect stages what the calls need, and keeps what they tell.
func (f *botCalls) expect(t *testing.T, bots map[types.IDV7]integrations.Integration) {
	t.Helper()
	m := f.m
	able := func(id types.IDV7) (integrations.Integration, bool) {
		in, ok := bots[id]
		return in, ok && !f.off
	}
	m.callBots.EXPECT().CallBot(mock.Anything, f.ws, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _, bot types.IDV7, _ ...pgx.Tx) (integrations.Integration, error) {
			if in, ok := able(bot); ok {
				return in, nil
			}
			return integrations.Integration{}, integrations.ErrCannotJoinCalls
		}).Maybe()
	m.callBots.EXPECT().CallBots(mock.Anything, f.ws, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ types.IDV7, list []types.IDV7, _ ...pgx.Tx,
		) (map[types.IDV7]integrations.Integration, error) {
			out := map[types.IDV7]integrations.Integration{}
			for _, id := range list {
				if in, ok := able(id); ok {
					out[id] = in
				}
			}
			return out, nil
		}).Maybe()
	m.callBots.EXPECT().LogoURL(mock.Anything, "abc").Return("https://api.example.com/logo").Maybe()
	m.integrations.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ pgx.Tx, c integrationevents.Change) error {
			if strings.HasPrefix(c.Type, "call.") {
				f.told = append(f.told, c)
			}
			return nil
		}).Maybe()
	m.notifications.EXPECT().Notify(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ pgx.Tx, p notifications.NotifyParams) ([]types.IDV7, error) {
			f.notified = append(f.notified, p)
			return p.Users, nil
		}).Maybe()
	m.workspaces.On("Get", mock.Anything, f.ws).Return(testhelpers.GetTestWorkspace(t), nil).Maybe()
	m.workspaceSettings.On("Int", mock.Anything, f.ws, chats.WorkspaceCallMaxParticipants).
		Return(int64(2), nil).Maybe()
	m.workspaceSettings.On("Bool", mock.Anything, f.ws, chats.WorkspacePrivateEnabled).Return(true, nil).Maybe()
	m.settings.On("GetString", mock.Anything, chats.SettingsCategory, chats.SettingsCallICEURLs).
		Return("", nil).Maybe()
	m.settings.On("GetInt64", mock.Anything, chats.SettingsCategory, mock.Anything).
		Return(int64(0), nil).Maybe()
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			switch msg := args.Get(2).(type) {
			case *messages.ChatEvent:
				f.live = append(f.live, msg)
			case *messages.CallBotChanged:
				assert.Equal(t, broker.ChannelChat, args.Get(1))
				f.sfu = append(f.sfu, msg.Change)
			}
		}).Return(types.NewIDV7Random(), nil).Maybe()
	for n := range 6 {
		args := []any{mock.Anything}
		for range n + 1 {
			args = append(args, mock.Anything)
		}
		m.broker.On("Flush", args...).Maybe()
	}
}

func (f *botCalls) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.tx.Exec(t.Context(), sql, args...)
	require.NoError(t, err, sql)
}

func (f *botCalls) addUser(t *testing.T, id types.IDV7, kind string) {
	t.Helper()
	f.exec(t, `INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, $3)`,
		id, id.String()+"@busy.test", kind)
	f.exec(t, `INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, id, f.ws)
}

// forget drops what was told until now.
func (f *botCalls) forget() {
	f.live, f.sfu, f.told, f.notified = nil, nil, nil, nil
}

func (f *botCalls) start(t *testing.T) types.IDV7 {
	t.Helper()
	a, err := f.StartCall(t.Context(), f.ws, f.channel, repository.ChatCallKindAudio, "web", chats.Actor{User: f.ada})
	require.NoError(t, err)
	_, err = f.JoinCall(t.Context(), f.ws, f.channel, a.Call.ID, "web", chats.Actor{User: f.bob})
	require.NoError(t, err)
	return a.Call.ID
}

func (f *botCalls) invite(t *testing.T, call types.IDV7) types.IDV7 {
	t.Helper()
	out, err := f.InviteBot(t.Context(), f.ws, f.channel, call, chats.InviteBotParams{Bot: f.minutes},
		chats.Actor{User: f.ada})
	require.NoError(t, err)
	return out.Bot.ID
}

func (f *botCalls) join(t *testing.T, bot types.IDV7) (chats.CallAccess, chats.BotCall) {
	t.Helper()
	a, c, err := f.JoinCallAsBot(t.Context(), f.joining(bot))
	require.NoError(t, err)
	return a, c
}

func (f *botCalls) joining(bot types.IDV7) chats.JoinBotParams {
	return chats.JoinBotParams{
		Workspace: f.ws, Bot: bot, User: f.minutes, Device: "bot", Reason: reason, PrivacyURL: terms,
	}
}

func (f *botCalls) answer(t *testing.T, call, bot, user types.IDV7, a repository.ChatCallBotAnswer) chats.CallConsent {
	t.Helper()
	c, err := f.AnswerCallBot(t.Context(), f.ws, f.channel, call, bot, a, reader(user))
	require.NoError(t, err)
	return c
}

func (f *botCalls) current(t *testing.T, user types.IDV7) chats.Call {
	t.Helper()
	c, err := f.OngoingCall(t.Context(), f.ws, f.channel, chats.Actor{User: user})
	require.NoError(t, err)
	return c
}

func (f *botCalls) envelope(t *testing.T, msg messages.Message) *messages.Envelope {
	t.Helper()
	env, err := messages.NewEnvelope(string(broker.ChannelNormal), msg, types.NullIDV7{})
	require.NoError(t, err)
	return env
}

func reader(user types.IDV7) chats.CallReader {
	return chats.CallReader{User: user, Locale: repository.LocaleFrFR}
}

const (
	accepted = repository.ChatCallBotAnswerAccepted
	refused  = repository.ChatCallBotAnswerRefused
)

func Test_InviteBot_SQL(t *testing.T) {
	t.Run("by who started the call only, one at a time", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		assert.True(t, f.current(t, f.ada).CanInviteBot)
		assert.False(t, f.current(t, f.bob).CanInviteBot)
		params := chats.InviteBotParams{Bot: f.minutes}
		_, err := f.InviteBot(t.Context(), f.ws, f.channel, call, params, chats.Actor{User: f.bob})
		require.ErrorIs(t, err, chats.ErrNotBotManager)
		_, err = f.InviteBot(t.Context(), f.ws, f.channel, call, params,
			chats.Actor{User: f.bob, WorkspaceAdmin: true})
		require.ErrorIs(t, err, chats.ErrNotBotManager)
		_, err = f.InviteBot(t.Context(), f.ws, f.channel, call, chats.InviteBotParams{Bot: f.bob},
			chats.Actor{User: f.ada})
		require.ErrorIs(t, err, chats.ErrBotCannotJoinCalls)

		f.forget()
		out, err := f.InviteBot(t.Context(), f.ws, f.channel, call, params, chats.Actor{User: f.ada})
		require.NoError(t, err)
		assert.Equal(t, chats.CallBotInvited, out.Bot.State)
		assert.Equal(t, "Minutes", out.Bot.Name)
		assert.Equal(t, "https://api.example.com/logo", out.Bot.LogoURL)
		assert.Equal(t, &chats.CallBotInviter{User: f.ada, Name: "Ada"}, out.Bot.InvitedBy)
		require.NotNil(t, out.Bot.ExpiresAt)
		assert.WithinDuration(t, time.Now().Add(time.Minute), *out.Bot.ExpiresAt, 5*time.Second)
		assert.True(t, out.Call.CanRemoveBot)
		assert.False(t, out.Call.CanInviteBot)
		assert.Len(t, out.Call.Participants, 2, "never among the people")

		require.Len(t, f.told, 1)
		assert.Equal(t, integrationevents.CallInvited, f.told[0].Type)
		assert.Equal(t, []types.IDV7{f.minutes}, f.told[0].Users)
		about, ok := f.told[0].Data.(chats.BotCall)
		require.True(t, ok)
		assert.Equal(t, out.Bot.ID, about.ID)
		assert.Equal(t, chats.BotCallInChannel, about.Kind)
		assert.Equal(t, "design", about.Chat.Name)
		require.Len(t, about.Participants, 2)
		for _, p := range about.Participants {
			assert.NotEmpty(t, p.Name)
			assert.True(t, p.Present)
			assert.Nil(t, p.Answer)
		}
		assert.Equal(t, []callcontrol.BotChanged{{Call: call, Bot: out.Bot.ID, Notify: callcontrol.NotifyRoom}}, f.sfu)
		require.Len(t, f.live, 1)
		assert.Equal(t, chats.EventCallUpdated, f.live[0].EventType)
		assert.NotContains(t, string(f.live[0].Data), "can_invite_bot")
		assert.NotContains(t, string(f.live[0].Data), "can_remove_bot")

		_, err = f.InviteBot(t.Context(), f.ws, f.channel, call, chats.InviteBotParams{Bot: f.other},
			chats.Actor{User: f.ada})
		require.ErrorIs(t, err, chats.ErrBotAlreadyInCall)
	})

	t.Run("not in groups, direct nor private chats", func(t *testing.T) {
		for _, c := range []string{
			`UPDATE chats SET visibility = 'private', mls_epoch = 0 WHERE id = $1`,
			`UPDATE chats SET kind = 'group', visibility = 'private', mls_epoch = 0, name = NULL WHERE id = $1`,
		} {
			f := newBotCalls(t)
			call := f.start(t)
			f.exec(t, c, f.channel)
			_, err := f.InviteBot(t.Context(), f.ws, f.channel, call, chats.InviteBotParams{Bot: f.minutes},
				chats.Actor{User: f.ada})
			require.ErrorIs(t, err, chats.ErrBotNotAllowedInCall, c)
			assert.False(t, f.current(t, f.ada).CanInviteBot)
		}
	})

	t.Run("told of a project it sees only", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		project := types.NewIDV7Random()
		f.exec(t, `INSERT INTO projects (id, name, workspace, slug, private) VALUES ($1, 'Site', $2, 'site', TRUE)`,
			project, f.ws)
		p := projectsMocks.NewProject(t)
		p.On("Workspace").Return(f.ws)
		p.On("Private").Return(true)
		p.On("IsMember", mock.Anything, f.ada).Return(true, nil)
		f.m.projects.On("Get", mock.Anything, project).Return(p, nil)
		params := chats.InviteBotParams{Bot: f.minutes, Project: &project}
		out, err := f.InviteBot(t.Context(), f.ws, f.channel, call, params, chats.Actor{User: f.ada})
		require.NoError(t, err)
		assert.True(t, out.ProjectHidden)
		about, _ := f.told[0].Data.(chats.BotCall)
		assert.Nil(t, about.Project)
		require.NoError(t, f.RemoveBot(t.Context(), f.ws, f.channel, call, out.Bot.ID, chats.Actor{User: f.ada}))

		f.exec(t, `INSERT INTO users_projects ("user", project) VALUES ($1, $2)`, f.minutes, project)
		f.forget()
		out, err = f.InviteBot(t.Context(), f.ws, f.channel, call, params, chats.Actor{User: f.ada})
		require.NoError(t, err)
		assert.False(t, out.ProjectHidden)
		about, _ = f.told[0].Data.(chats.BotCall)
		assert.Equal(t, &chats.BotCallProject{ID: project, Name: "Site"}, about.Project)

		hidden := types.NewIDV7Random()
		f.m.projects.On("Get", mock.Anything, hidden).Return(nil, projects.ErrNoSuchProject)
		require.NoError(t, f.RemoveBot(t.Context(), f.ws, f.channel, call, out.Bot.ID, chats.Actor{User: f.ada}))
		_, err = f.InviteBot(t.Context(), f.ws, f.channel, call,
			chats.InviteBotParams{Bot: f.minutes, Project: &hidden}, chats.Actor{User: f.ada})
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})
}

func Test_JoinCallAsBot_SQL(t *testing.T) {
	t.Run("with its reason and its privacy link in English", func(t *testing.T) {
		f := newBotCalls(t)
		bot := f.invite(t, f.start(t))
		for name, change := range map[string]func(*chats.JoinBotParams){
			"no reason":    func(p *chats.JoinBotParams) { p.Reason = nil },
			"no English":   func(p *chats.JoinBotParams) { p.Reason = integrations.LocalizedText{"fr_FR": "Oui"} },
			"too long":     func(p *chats.JoinBotParams) { p.Reason = map[string]string{"en_US": strings.Repeat("é", 501)} },
			"no link":      func(p *chats.JoinBotParams) { p.PrivacyURL = nil },
			"not https":    func(p *chats.JoinBotParams) { p.PrivacyURL = map[string]string{"en_US": "http://example.com"} },
			"not a link":   func(p *chats.JoinBotParams) { p.PrivacyURL = map[string]string{"en_US": "javascript:alert(1)"} },
			"credentials":  func(p *chats.JoinBotParams) { p.PrivacyURL = map[string]string{"en_US": "https://a:b@example.com"} },
			"a bad French": func(p *chats.JoinBotParams) { p.PrivacyURL = map[string]string{"en_US": terms["en_US"], "fr_FR": "/x"} },
		} {
			p := f.joining(bot)
			change(&p)
			_, _, err := f.JoinCallAsBot(t.Context(), p)
			var invalid *chats.InvalidBotTextsError
			require.ErrorAs(t, err, &invalid, name)
		}
		stranger := f.joining(bot)
		stranger.User = f.other
		_, _, err := f.JoinCallAsBot(t.Context(), stranger)
		require.ErrorIs(t, err, chats.ErrNoSuchBot)
	})

	t.Run("listens, comes back with the same texts, leaves", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.forget()
		access, about := f.join(t, bot)
		claims := claimsOf(t, access)
		assert.Equal(t, bot, claims.Bot)
		assert.Equal(t, call, claims.Call)
		assert.Equal(t, chats.CallBotListening, about.State)
		require.Len(t, f.sfu, 1)
		assert.Empty(t, f.sfu[0].Left)
		shown := f.current(t, f.bob)
		require.Len(t, shown.Bots, 1)
		assert.Equal(t, chats.CallBotListening, shown.Bots[0].State)
		assert.NotNil(t, shown.Bots[0].JoinedAt)
		assert.Nil(t, shown.Bots[0].ExpiresAt)
		assert.Len(t, shown.Participants, 2)
		list, err := f.CallsOfBot(t.Context(), f.ws, f.minutes)
		require.NoError(t, err)
		require.Len(t, list, 1)
		none, err := f.CallsOfBot(t.Context(), f.ws, f.other)
		require.NoError(t, err)
		assert.Empty(t, none)

		// Lost, as the SFU tells it; an older state changes nothing.
		f.forget()
		require.NoError(t, f.HandleCallBotState(t.Context(), f.tx,
			f.envelope(t, messages.NewCallBotState(f.ws, call, bot, false, 20))))
		require.NoError(t, f.HandleCallBotState(t.Context(), f.tx,
			f.envelope(t, messages.NewCallBotState(f.ws, call, bot, true, 10))))
		assert.Equal(t, chats.CallBotDisconnected, f.current(t, f.bob).Bots[0].State)
		assert.Len(t, f.sfu, 1)

		again := f.joining(bot)
		again.Reason = integrations.LocalizedText{"en_US": "Something else"}
		_, _, err = f.JoinCallAsBot(t.Context(), again)
		require.ErrorIs(t, err, chats.ErrBotTextsChanged)
		again.Reason, again.PrivacyURL = nil, nil
		_, _, err = f.JoinCallAsBot(t.Context(), again)
		require.NoError(t, err)
		require.NoError(t, f.HandleCallBotState(t.Context(), f.tx,
			f.envelope(t, messages.NewCallBotState(f.ws, call, bot, true, 30))))
		assert.Equal(t, chats.CallBotListening, f.current(t, f.bob).Bots[0].State)

		f.forget()
		require.ErrorIs(t, f.LeaveCallAsBot(t.Context(), f.ws, bot, f.other), chats.ErrNoSuchBot)
		for range 2 {
			require.NoError(t, f.LeaveCallAsBot(t.Context(), f.ws, bot, f.minutes))
		}
		require.Len(t, f.sfu, 1)
		assert.Equal(t, "left", f.sfu[0].Left)
		assert.Empty(t, f.told, "it knows")
		require.Len(t, f.live, 1)
		assert.Contains(t, string(f.live[0].Data), `"bot_left":{"id":"`+bot.String())
		assert.Empty(t, f.current(t, f.bob).Bots)
		_, _, err = f.JoinCallAsBot(t.Context(), f.joining(bot))
		require.ErrorIs(t, err, chats.ErrBotGone)
	})

	t.Run("refuses the invitation: who invited is told why", func(t *testing.T) {
		for _, reason := range []integrations.LocalizedText{nil, {"en_US": " Not set up yet. ", "fr_FR": "Pas prêt."}} {
			f := newBotCalls(t)
			call := f.start(t)
			bot := f.invite(t, call)
			f.forget()
			refusal := chats.RefuseBotParams{Workspace: f.ws, Bot: bot, User: f.minutes, Reason: reason}
			bad := refusal
			bad.Reason = integrations.LocalizedText{"fr_FR": "Non"}
			var invalid *chats.InvalidBotTextsError
			require.ErrorAs(t, f.RefuseCallAsBot(t.Context(), bad), &invalid)
			bad = refusal
			bad.User = f.other
			require.ErrorIs(t, f.RefuseCallAsBot(t.Context(), bad), chats.ErrNoSuchBot)
			assert.Empty(t, f.notified)

			for range 2 {
				require.NoError(t, f.RefuseCallAsBot(t.Context(), refusal))
			}
			require.Len(t, f.sfu, 1)
			assert.Equal(t, "left", f.sfu[0].Left)
			assert.Empty(t, f.told, "it knows")
			assert.Empty(t, f.current(t, f.bob).Bots)
			assert.NotContains(t, string(f.live[0].Data), "set up", "only who invited it reads the reason")
			require.Len(t, f.notified, 1)
			assert.Equal(t, chats.NotificationBotNotJoined, f.notified[0].Kind)
			assert.Equal(t, []types.IDV7{f.ada}, f.notified[0].Users)
			said := ""
			if reason != nil {
				said = `, "reason": {"en_US": "Not set up yet.", "fr_FR": "Pas prêt."}`
			}
			assert.JSONEq(t, `{"bot": "`+f.minutes.String()+`", "name": "Minutes", "call": "`+call.String()+
				`", "chat": "`+f.channel.String()+`", "refused": true`+said+`}`, string(f.notified[0].Data))
			_, _, err := f.JoinCallAsBot(t.Context(), f.joining(bot))
			require.ErrorIs(t, err, chats.ErrBotGone)
			f.invite(t, call)
		}
	})

	t.Run("refuses once it joined: leaves, and notifies nobody", func(t *testing.T) {
		f := newBotCalls(t)
		bot := f.invite(t, f.start(t))
		f.join(t, bot)
		require.NoError(t, f.RefuseCallAsBot(t.Context(), chats.RefuseBotParams{
			Workspace: f.ws, Bot: bot, User: f.minutes, Reason: integrations.LocalizedText{"en_US": "No"},
		}))
		assert.Empty(t, f.current(t, f.bob).Bots)
		assert.Empty(t, f.notified)
	})

	t.Run("removed by who started the call, even once they left it", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.join(t, bot)
		require.NoError(t, f.LeaveCall(t.Context(), f.ws, f.channel, call, "web", chats.Actor{User: f.ada}))
		require.ErrorIs(t, f.RemoveBot(t.Context(), f.ws, f.channel, call, bot, chats.Actor{User: f.bob}),
			chats.ErrNotBotManager)
		f.forget()
		require.NoError(t, f.RemoveBot(t.Context(), f.ws, f.channel, call, bot, chats.Actor{User: f.ada}))
		require.Len(t, f.told, 1)
		assert.Equal(t, integrationevents.CallBotRemoved, f.told[0].Type)
		assert.Equal(t, chats.BotRemoved{Bot: bot, Call: call, Reason: repository.ChatCallBotLeftRemoved},
			f.told[0].Data)
		assert.Equal(t, "removed", f.sfu[0].Left)
		assert.NotEqual(t, bot, f.invite(t, call), "another presence")
	})

	t.Run("a call with only a bot left in it ends", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		message := types.NewIDV7Random()
		f.exec(t, `INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, payload)
			VALUES ($1, $2, $3, 100, $4, 'call', '{}')`, f.ws, message, f.channel, f.ada)
		f.exec(t, `UPDATE chats_calls SET message = $1 WHERE id = $2`, message, call)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.forget()
		for _, u := range []types.IDV7{f.ada, f.bob} {
			require.NoError(t, f.LeaveCall(t.Context(), f.ws, f.channel, call, "web", chats.Actor{User: u}))
		}
		_, err := f.OngoingCall(t.Context(), f.ws, f.channel, chats.Actor{User: f.ada})
		require.ErrorIs(t, err, chats.ErrNoSuchCall)
		require.Len(t, f.told, 1)
		assert.Equal(t, integrationevents.CallEnded, f.told[0].Type)
		var payload struct {
			People []types.IDV7 `json:"people"`
			Bots   []types.IDV7 `json:"bots"`
		}
		var raw []byte
		require.NoError(t, f.tx.QueryRow(t.Context(), `SELECT payload FROM chats_messages WHERE id = $1`,
			message).Scan(&raw))
		require.NoError(t, json.Unmarshal(raw, &payload))
		assert.ElementsMatch(t, []types.IDV7{f.ada, f.bob}, payload.People)
		assert.Equal(t, []types.IDV7{f.minutes}, payload.Bots)
		_, _, err = f.JoinCallAsBot(t.Context(), f.joining(bot))
		require.ErrorIs(t, err, chats.ErrBotGone)
	})

	t.Run("no guest comes in with only a bot there", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		f.exec(t, `UPDATE chats SET visibility = 'public' WHERE id = $1`, f.channel)
		f.join(t, f.invite(t, call))
		f.exec(t, `UPDATE chats_calls_participants SET left_at = NOW() WHERE call = $1`, call)
		_, err := f.JoinCallAsGuest(t.Context(), f.ws, call, chats.CallGuest{ID: f.cleo, Name: "Cleo"}, "web")
		require.ErrorIs(t, err, chats.ErrNobodyInCall)
	})
}

func Test_CallConsents_SQL(t *testing.T) {
	t.Run("nobody is heard before they accept", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		list, err := f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.ada))
		require.NoError(t, err)
		assert.Empty(t, list, "its reason is not known yet")
		_, err = f.AnswerCallBot(t.Context(), f.ws, f.channel, call, bot, accepted, reader(f.ada))
		require.ErrorIs(t, err, chats.ErrBotGone)

		f.join(t, bot)
		list, err = f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.ada))
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, chats.CallConsent{
			Bot: bot, Reason: reason["fr_FR"], ReasonLocale: repository.LocaleFrFR,
			PrivacyURL: terms["en_US"], PrivacyLocale: repository.LocaleEnUS, Heard: []chats.HeardPerson{},
		}, list[0])
	})

	t.Run("each answers for themselves, and others never learn who refused", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.forget()

		c := f.answer(t, call, bot, f.ada, accepted)
		assert.Equal(t, int64(1), c.AnswerNumber)
		assert.Equal(t, []chats.HeardPerson{{User: f.ada}}, c.Heard)
		require.Len(t, f.sfu, 1)
		assert.Equal(t, callcontrol.BotChanged{
			Call: call, Bot: bot, Notify: callcontrol.NotifyRoom,
			Answers: []callcontrol.BotAnswer{{User: f.ada, Number: 1, Accepted: true}},
		}, f.sfu[0])

		f.forget()
		c = f.answer(t, call, bot, f.bob, refused)
		assert.Equal(t, refused, *c.Answer)
		require.Len(t, f.sfu, 1)
		assert.Equal(t, callcontrol.NotifyPerson, f.sfu[0].Notify, "their own devices only")
		assert.Empty(t, f.live, "nothing in the log of the chat")
		require.Len(t, f.told, 1)
		assert.Equal(t, integrationevents.CallConsentChanged, f.told[0].Type)
		assert.Equal(t, chats.BotConsentChanged{Bot: bot, Call: call, User: f.bob, Name: "Bob", Answer: refused},
			f.told[0].Data)
		list, err := f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.ada))
		require.NoError(t, err)
		assert.Equal(t, []chats.HeardPerson{{User: f.ada}}, list[0].Heard)

		// The same answer again changes nothing; another is the next one.
		f.forget()
		assert.Equal(t, int64(1), f.answer(t, call, bot, f.ada, accepted).AnswerNumber)
		assert.Empty(t, f.sfu)
		c = f.answer(t, call, bot, f.ada, refused)
		assert.Equal(t, int64(2), c.AnswerNumber)
		assert.Empty(t, c.Heard)
		assert.Equal(t, callcontrol.NotifyRoom, f.sfu[0].Notify, "it hears someone less")

		_, err = f.AnswerCallBot(t.Context(), f.ws, f.channel, call, bot, "maybe", reader(f.ada))
		require.ErrorIs(t, err, chats.ErrInvalidBotAnswer)
		_, err = f.AnswerCallBot(t.Context(), f.ws, types.NewIDV7Random(), call, bot, accepted, reader(f.ada))
		require.ErrorIs(t, err, chats.ErrNoSuchCall, "of another chat")
	})

	t.Run("accepting takes a device in the call, refusing does not", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.answer(t, call, bot, f.bob, accepted)
		f.forget()
		require.NoError(t, f.LeaveCall(t.Context(), f.ws, f.channel, call, "web", chats.Actor{User: f.bob}))
		assert.Contains(t, f.sfu, callcontrol.BotChanged{Call: call, Bot: bot, Notify: callcontrol.NotifyRoom})
		_, err := f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.bob))
		require.ErrorIs(t, err, chats.ErrNotInCall)
		assert.Equal(t, int64(2), f.answer(t, call, bot, f.bob, refused).AnswerNumber)
		_, err = f.AnswerCallBot(t.Context(), f.ws, f.channel, call, bot, accepted, reader(f.bob))
		require.ErrorIs(t, err, chats.ErrNotInCall)

		require.NoError(t, f.LeaveCall(t.Context(), f.ws, f.channel, call, "web", chats.Actor{User: f.ada}))
		_, err = f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.ada))
		require.ErrorIs(t, err, chats.ErrCallEnded)
		_, err = f.AnswerCallBot(t.Context(), f.ws, f.channel, call, bot, refused, reader(f.ada))
		require.ErrorIs(t, err, chats.ErrCallEnded)
	})

	t.Run("a refusal the SFU took is recorded, unless answered since", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.answer(t, call, bot, f.ada, accepted)
		refuse := func(number int64) {
			t.Helper()
			require.NoError(t, f.HandleCallAudioRefused(t.Context(), f.tx,
				f.envelope(t, messages.NewCallAudioRefused(f.ws, call, bot, f.ada, false, number))))
		}
		answered := func() chats.CallConsent {
			t.Helper()
			list, err := f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.ada))
			require.NoError(t, err)
			return list[0]
		}
		refuse(0)
		assert.Equal(t, accepted, *answered().Answer, "accepted since")
		refuse(5)
		assert.Equal(t, refused, *answered().Answer)
		assert.Equal(t, int64(6), answered().AnswerNumber, "after the one the SFU knew")
		f.forget()
		refuse(6)
		assert.Empty(t, f.sfu, "refused already")
		assert.Equal(t, int64(7), f.answer(t, call, bot, f.ada, accepted).AnswerNumber)
	})

	t.Run("asked again when the bot is invited again", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.answer(t, call, bot, f.ada, accepted)
		require.NoError(t, f.RemoveBot(t.Context(), f.ws, f.channel, call, bot, chats.Actor{User: f.ada}))
		_, err := f.AnswerCallBot(t.Context(), f.ws, f.channel, call, bot, refused, reader(f.ada))
		require.ErrorIs(t, err, chats.ErrBotGone)
		again := f.invite(t, call)
		f.join(t, again)
		list, err := f.CallConsents(t.Context(), f.ws, f.channel, call, reader(f.ada))
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, again, list[0].Bot)
		assert.Nil(t, list[0].Answer)
		assert.Empty(t, list[0].Heard)
	})

	t.Run("a guest answers too, and their answers go with them", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		f.exec(t, `UPDATE chats SET visibility = 'public' WHERE id = $1`, f.channel)
		require.NoError(t, f.LeaveCall(t.Context(), f.ws, f.channel, call, "web", chats.Actor{User: f.bob}))
		guest := chats.CallReader{User: f.cleo, Guest: true, Locale: repository.LocaleEnUS}
		_, err := f.JoinCallAsGuest(t.Context(), f.ws, call, chats.CallGuest{ID: f.cleo, Name: "Cleo"}, "web")
		require.NoError(t, err)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.forget()
		c, err := f.AnswerGuestCallBot(t.Context(), f.ws, call, bot, accepted, guest)
		require.NoError(t, err)
		assert.Equal(t, []chats.HeardPerson{{User: f.cleo, External: true}}, c.Heard)
		assert.Equal(t, []callcontrol.BotAnswer{{User: f.cleo, Guest: true, Number: 1, Accepted: true}},
			f.sfu[0].Answers)
		assert.Equal(t, chats.BotConsentChanged{
			Bot: bot, Call: call, User: f.cleo, Name: "Cleo", Extern: true, Answer: accepted,
		}, f.told[0].Data)
		list, err := f.GuestCallConsents(t.Context(), f.ws, call, guest)
		require.NoError(t, err)
		require.Len(t, list, 1)
		_, err = f.GuestCallConsents(t.Context(), f.ws, call, chats.CallReader{User: f.cleo})
		require.ErrorIs(t, err, chats.ErrNotInCall, "no member has a guest's identifier")

		f.exec(t, `DELETE FROM guests WHERE id = $1`, f.cleo)
		var left int
		require.NoError(t, f.tx.QueryRow(t.Context(), `SELECT COUNT(*) FROM chats_calls_bots_answers WHERE bot = $1`,
			bot).Scan(&left))
		assert.Zero(t, left)
	})
}

func Test_SweepCallBots_SQL(t *testing.T) {
	t.Run("an invitation expires after a minute, and who invited is told", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.forget()
		n, err := f.SweepCallBots(t.Context(), time.Now())
		require.NoError(t, err)
		assert.Zero(t, n)
		n, err = f.SweepCallBots(t.Context(), time.Now().Add(chats.BotInvitationTTL+time.Second))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, "expired", f.sfu[0].Left)
		require.Len(t, f.notified, 1)
		assert.Equal(t, chats.NotificationBotNotJoined, f.notified[0].Kind)
		assert.Equal(t, []types.IDV7{f.ada}, f.notified[0].Users)
		assert.JSONEq(t, `{"bot": "`+f.minutes.String()+`", "name": "Minutes", "call": "`+call.String()+
			`", "chat": "`+f.channel.String()+`"}`, string(f.notified[0].Data))
		_, _, err = f.JoinCallAsBot(t.Context(), f.joining(bot))
		require.ErrorIs(t, err, chats.ErrBotInvitationExpired)
		f.invite(t, call)
	})

	t.Run("out once its integration is off", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		bot := f.invite(t, call)
		f.join(t, bot)
		f.forget()
		f.off = true
		n, err := f.SweepCallBots(t.Context(), time.Now())
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, "integration_off", f.sfu[0].Left)
		assert.Empty(t, f.notified)
		assert.Empty(t, f.current(t, f.ada).Bots)
	})

	t.Run("disconnected when it never reached the media server", func(t *testing.T) {
		f := newBotCalls(t)
		call := f.start(t)
		f.join(t, f.invite(t, call))
		n, err := f.SweepCallBots(t.Context(), time.Now().Add(2*time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, chats.CallBotDisconnected, f.current(t, f.ada).Bots[0].State)
	})
}

func Test_EventCallBots_SQL(t *testing.T) {
	newEvent := func(t *testing.T, f *botCalls, rrule string) chats.EventTarget {
		t.Helper()
		id := types.NewIDV7Random()
		f.exec(t, `INSERT INTO calendars_events (workspace, id, calendar, uid, starts_at, ends_at, time_zone, title,
			created_by, call_enabled, rrule) VALUES ($1, $2, $3, $4, NOW(), NOW() + INTERVAL '1 hour', 'UTC',
			'Review', $5, TRUE, NULLIF($6, ''))`, f.ws, id, f.calendar, id.String(), f.ada, rrule)
		for _, u := range []types.IDV7{f.bob, f.minutes} {
			f.exec(
				t,
				`INSERT INTO calendars_attendees (workspace, event, "user", answer) VALUES ($1, $2, $3, 'accepted')`,
				f.ws,
				id,
				u,
			)
		}
		return chats.EventTarget{Workspace: f.ws, Event: id}
	}

	t.Run("a bot attendee is invited when the call starts, for the creator", func(t *testing.T) {
		f := newBotCalls(t)
		target := newEvent(t, f, "")
		a, err := f.StartEventCall(t.Context(), target, repository.ChatCallKindVideo, "web", f.bob)
		require.NoError(t, err)
		require.Len(t, a.Call.Bots, 1)
		assert.Equal(t, &chats.CallBotInviter{User: f.ada, Name: "Ada"}, a.Call.Bots[0].InvitedBy)
		about, _ := f.told[0].Data.(chats.BotCall)
		assert.Equal(t, chats.BotCallInEvent, about.Kind)
		assert.Equal(t, "Review", about.Event.Title)
		assert.Equal(t, []chats.BotCallAttendee{{User: f.ada, Name: "Ada"}, {User: f.bob, Name: "Bob"}},
			about.Event.Attendees)
		bot := a.Call.Bots[0].ID
		f.join(t, bot)
		c, err := f.AnswerEventCallBot(t.Context(), target, bot, accepted, reader(f.bob))
		require.NoError(t, err)
		assert.Equal(t, accepted, *c.Answer)
		list, err := f.EventCallConsents(t.Context(), target, reader(f.bob))
		require.NoError(t, err)
		assert.Len(t, list, 1)
		_, err = f.EventCallConsents(t.Context(), target, reader(f.ada))
		require.ErrorIs(t, err, chats.ErrNotInCall)

		// Its creator, who is not in the call, removes it: not invited by
		// itself again when the call starts again, but by hand.
		require.ErrorIs(t, f.RemoveBotFromEvent(t.Context(), target, bot, chats.Actor{User: types.NewIDV7Random()},
			false), chats.ErrNotBotManager)
		require.NoError(t, f.RemoveBotFromEvent(t.Context(), target, bot, chats.Actor{User: f.ada}, true))
		require.NoError(t, f.LeaveEventCall(t.Context(), target, "web", f.bob))
		_, err = f.EventCallConsents(t.Context(), target, reader(f.bob))
		require.ErrorIs(t, err, chats.ErrCallEnded)
		a, err = f.StartEventCall(t.Context(), target, repository.ChatCallKindVideo, "web", f.bob)
		require.NoError(t, err)
		assert.Empty(t, a.Call.Bots)
		out, err := f.InviteBotToEvent(t.Context(), target, chats.InviteBotParams{Bot: f.minutes},
			chats.Actor{User: f.ada}, true)
		require.NoError(t, err)
		assert.True(t, out.Call.CanRemoveBot)
	})

	t.Run("at each occurrence, removed from one or not", func(t *testing.T) {
		f := newBotCalls(t)
		target := newEvent(t, f, "FREQ=DAILY")
		first, second := time.Now().UTC().Truncate(time.Second), time.Now().UTC().Truncate(time.Second).AddDate(0, 0, 1)
		target.Occurrence = &first
		a, err := f.StartEventCall(t.Context(), target, repository.ChatCallKindVideo, "web", f.ada)
		require.NoError(t, err)
		require.NoError(t, f.RemoveBotFromEvent(t.Context(), target, a.Call.Bots[0].ID, chats.Actor{User: f.ada}, true))
		f.forget()
		target.Occurrence = &second
		a, err = f.StartEventCall(t.Context(), target, repository.ChatCallKindVideo, "web", f.ada)
		require.NoError(t, err)
		require.Len(t, a.Call.Bots, 1)
		_, err = f.SweepCallBots(t.Context(), time.Now().Add(2*time.Minute))
		require.NoError(t, err)
		require.Len(t, f.notified, 1)
		var data struct {
			Event      types.IDV7 `json:"event"`
			Occurrence time.Time  `json:"occurrence"`
		}
		require.NoError(t, json.Unmarshal(f.notified[0].Data, &data))
		assert.Equal(t, target.Event, data.Event)
		assert.True(t, second.Equal(data.Occurrence))
	})

	t.Run("a bot that cannot come does not keep the call from starting", func(t *testing.T) {
		f := newBotCalls(t)
		target := newEvent(t, f, "")
		f.off = true
		a, err := f.StartEventCall(t.Context(), target, repository.ChatCallKindVideo, "web", f.ada)
		require.NoError(t, err)
		assert.Empty(t, a.Call.Bots)
	})
}
