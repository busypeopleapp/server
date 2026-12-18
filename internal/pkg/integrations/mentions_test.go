package integrations_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

// mentionCase is a mention turned into bot.mentioned events: in a chat
// (scope), with the message as object; on a task (scope the project,
// object the task); or on a page (object the page).
type mentionCase struct {
	sourceCase

	thread, comment types.IDV7
}

func newMentionCase() mentionCase {
	return mentionCase{sourceCase: newSourceCase(), thread: types.NewIDV7Random(), comment: types.NewIDV7Random()}
}

// envelope is the mention of users, written where.
func (c mentionCase) envelope(t *testing.T, where string, users ...types.IDV7) *messages.Envelope {
	t.Helper()
	data := integrationevents.Mention{
		Where: where, Text: "<@" + users[0].String() + "> link this", Mentions: users, Author: &c.actor,
	}
	src := &messages.IntegrationSource{
		WorkspaceID: c.ws,
		Event:       integrationevents.BotMentioned,
		ActorID:     types.NewNullIDV7FromIDV7(&c.actor),
		ScopeID:     types.NewNullIDV7FromIDV7(&c.project),
		ObjectID:    c.task,
		Users:       users,
		At:          c.at,
	}
	switch where {
	case integrationevents.MentionInMessage:
		data.ThreadRoot = &c.task
		data.Message = map[string]any{"id": c.task, "chat": c.project, "body": data.Text}
	case integrationevents.MentionInPageComment:
		src.ScopeID = types.NullIDV7{}
		data.Thread, data.Comment = &c.thread, &c.comment
	default:
		data.Thread, data.Comment = &c.thread, &c.comment
	}
	b, err := json.Marshal(data)
	require.NoError(t, err)
	src.Data = b
	env, err := messages.NewEnvelope(string(broker.ChannelNormal), src, types.NullIDV7{})
	require.NoError(t, err)
	return env
}

// expectSeesChat expects whether the bot sees the chat read.
func (m *mocks) expectSeesChat(c mentionCase, r row, sees bool) {
	m.write.ExpectQuery("-- name: IntegrationBotSeesChat").WithArgs(r.bot, c.ws, c.project).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(sees))
}

// expectStoredPayload expects an event stored for r, decoded into p.
func (m *mocks) expectStoredPayload(r row, p *integrations.Payload) {
	m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	m.write.ExpectQuery("-- name: InsertIntegrationEvent").
		WithArgs(r.id, r.workspace, string(integrations.EventBotMentioned), payloadArg{p}, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
	m.expectAnnounced(r, nil)
}

func Test_Instance_HandleSource_mentions(t *testing.T) {
	chatsRead := []integrations.Scope{integrations.ScopeChatsRead}
	mentioned := integrations.EventBotMentioned

	t.Run("in a message, as its payload", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesChat(c, r, true)
		var p integrations.Payload
		m.expectStoredPayload(r, &p)
		other := types.NewIDV7Random()
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInMessage, r.bot, other)))

		assert.Equal(t, mentioned, p.Type)
		assert.Equal(t, &integrations.Actor{ID: c.actor, Kind: integrations.ActorPerson}, p.Actor)
		var o integrations.MentionObject
		require.NoError(t, json.Unmarshal(p.Object, &o))
		assert.Equal(t, "message", o.Where)
		assert.Equal(t, "<@"+r.bot.String()+"> link this", o.Text)
		assert.Equal(t, []types.IDV7{r.bot, other}, o.Mentions)
		assert.Equal(t, &c.actor, o.Author)
		assert.Equal(t, &c.project, o.Chat)
		assert.Equal(t, &c.task, o.ThreadRoot)
		var msg struct {
			ID types.IDV7 `json:"id"`
		}
		require.NoError(t, json.Unmarshal(o.Message, &msg))
		assert.Equal(t, c.task, msg.ID)
		assert.Nil(t, o.Task)
		assert.Nil(t, o.Page)
	})

	t.Run("only the bots mentioned are asked", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInMessage, types.NewIDV7Random())))
	})

	t.Run("not asked for by the manifest", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, integrations.EventMessageCreated))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, integrationevents.MentionInMessage, r.bot)))
	})

	t.Run("in a message, without chats:read", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith([]integrations.Scope{integrations.ScopeTasksRead}, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, integrationevents.MentionInMessage, r.bot)))
	})

	t.Run("in a chat the bot does not see, or an encrypted one", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		// The query leaves private (encrypted) chats out.
		m.expectSeesChat(c, r, false)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, integrationevents.MentionInMessage, r.bot)))
	})

	t.Run("the bot mentioning itself", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		c.actor = r.bot
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindBot)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, integrationevents.MentionInMessage, r.bot)))
	})

	t.Run("another bot mentioning it", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindBot)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, integrationevents.MentionInMessage, r.bot)))
	})

	t.Run("in a task comment, with the task", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith([]integrations.Scope{integrations.ScopeTasksWrite}, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c.sourceCase, r, true)
		m.expectTask(c.sourceCase, types.NullIDV7{})
		var p integrations.Payload
		m.expectStoredPayload(r, &p)
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInTaskComment, r.bot)))

		var o integrations.MentionObject
		require.NoError(t, json.Unmarshal(p.Object, &o))
		assert.Equal(t, "task_comment", o.Where)
		assert.Equal(t, &c.project, o.Project)
		require.NotNil(t, o.Task)
		assert.Equal(t, c.task, o.Task.ID)
		assert.Equal(t, int64(42), o.Task.Number)
		assert.Equal(t, &c.thread, o.Thread)
		assert.Equal(t, &c.comment, o.Comment)
		assert.Nil(t, o.Chat)
		assert.Empty(t, o.Message)
	})

	t.Run("in a task comment, without tasks:read", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInTaskComment, r.bot)))
	})

	t.Run("in a task comment of a private project the bot is not in", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith([]integrations.Scope{integrations.ScopeTasksRead}, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c.sourceCase, r, false)
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInTaskComment, r.bot)))
	})

	t.Run("in a page comment, with the page", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith([]integrations.Scope{integrations.ScopePagesRead}, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.pages.On("PageForBot", mock.Anything, tx, c.ws, r.bot, c.task).
			Return(integrations.PageObject{ID: c.task, Name: "Notes"}, true, nil).Once()
		var p integrations.Payload
		m.expectStoredPayload(r, &p)
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInPageComment, r.bot)))

		var o integrations.MentionObject
		require.NoError(t, json.Unmarshal(p.Object, &o))
		assert.Equal(t, "page_comment", o.Where)
		require.NotNil(t, o.Page)
		assert.Equal(t, "Notes", o.Page.Name)
		assert.Equal(t, &c.thread, o.Thread)
		assert.Equal(t, &c.comment, o.Comment)
		assert.Nil(t, o.Project)
	})

	t.Run("in a page comment, without pages:read", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith(chatsRead, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInPageComment, r.bot)))
	})

	t.Run("in a page the bot may not view", func(t *testing.T) {
		i, m := getInstance(t)
		c := newMentionCase()
		r := newRow(c.ws, manifestWith([]integrations.Scope{integrations.ScopePagesRead}, mentioned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.pages.On("PageForBot", mock.Anything, tx, c.ws, r.bot, c.task).
			Return(integrations.PageObject{}, false, nil).Once()
		require.NoError(t, i.HandleSource(t.Context(), tx,
			c.envelope(t, integrationevents.MentionInPageComment, r.bot)))
	})
}

func Test_Integration_Mentionable(t *testing.T) {
	removed := time.Now()
	read := []integrations.Scope{integrations.ScopePagesRead}
	mentioned := []integrations.Event{integrations.EventBotMentioned}
	for name, tc := range map[string]struct {
		in   integrations.Integration
		want bool
	}{
		"set up, hearing mentions": {
			integrations.Integration{SetUp: true, Manifest: integrations.Manifest{Scopes: read, Events: mentioned}}, true,
		},
		"not asking for bot.mentioned": {
			integrations.Integration{SetUp: true, Manifest: integrations.Manifest{Scopes: read}}, false,
		},
		"without a read scope": {
			integrations.Integration{SetUp: true, Manifest: integrations.Manifest{Events: mentioned}}, false,
		},
		"not set up": {
			integrations.Integration{Manifest: integrations.Manifest{Scopes: read, Events: mentioned}}, false,
		},
		"removed": {
			integrations.Integration{
				SetUp: true, RemovedAt: &removed, Manifest: integrations.Manifest{Scopes: read, Events: mentioned},
			},
			false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.in.Mentionable())
		})
	}
}
