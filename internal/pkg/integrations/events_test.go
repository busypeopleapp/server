package integrations_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// taskColumns are the columns of a task as events carry it.
var taskColumns = []string{
	"id", "project", "number", "parent_task", "name", "assignee", "status", "milestone", "sprint", "due_date",
	"completed_at", "closed", "archived_at", "created_by", "created_at", "updated_at",
}

// payloadArg matches an event's payload, decoding it into `into` to be
// checked. Its id is left out: the database gives it.
type payloadArg struct {
	into *integrations.Payload
}

// Match implements pgxmock.Argument.
func (a payloadArg) Match(v any) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return false
	}
	if _, ok = fields["id"]; !ok {
		return false
	}
	delete(fields, "id")
	b, err := json.Marshal(fields)
	return err == nil && json.Unmarshal(b, a.into) == nil
}

// sourceCase is a change turned into events.
type sourceCase struct {
	ws, actor, project, task types.IDV7
	at                       time.Time
}

func newSourceCase() sourceCase {
	return sourceCase{
		ws: types.NewIDV7Random(), actor: types.NewIDV7Random(), project: types.NewIDV7Random(),
		task: types.NewIDV7Random(), at: time.Now().Add(-time.Second).UTC().Truncate(time.Millisecond),
	}
}

// envelope is a change as the broker hands it.
func (c sourceCase) envelope(t *testing.T, event string, changes ...string) *messages.Envelope {
	t.Helper()
	env, err := messages.NewEnvelope(string(broker.ChannelNormal), &messages.IntegrationSource{
		WorkspaceID: c.ws,
		Event:       event,
		ActorID:     types.NewNullIDV7FromIDV7(&c.actor),
		ScopeID:     types.NewNullIDV7FromIDV7(&c.project),
		ObjectID:    c.task,
		Changes:     changes,
		At:          c.at,
	}, types.NullIDV7{})
	require.NoError(t, err)
	return env
}

// tx begins the transaction a handler runs in.
func tx(t *testing.T, m *mocks) pgx.Tx {
	t.Helper()
	m.write.ExpectBegin()
	tx, err := m.write.Begin(t.Context())
	require.NoError(t, err)
	return tx
}

// expectListening expects the integrations of the workspace read.
func (m *mocks) expectListening(ws types.IDV7, rs ...row) {
	rows := pgxmock.NewRows(integrationColumns)
	for _, r := range rs {
		rows = appendRow(rows, r)
	}
	m.write.ExpectQuery("-- name: SelectListeningIntegrations").WithArgs(ws).WillReturnRows(rows)
}

// appendRow adds an integration's row to rows.
func appendRow(rows *pgxmock.Rows, r row) *pgxmock.Rows {
	now := time.Now()
	return rows.AddRow(
		r.id, r.workspace, r.bot, r.manifestURL, r.handle, r.manifest.JSON(), r.manifest.Digest(), nil,
		nil, r.state, r.secretHash, int32(1), nil, nil, nil,
		now, nil, nil, types.NullIDV7{}, now, r.removedAt,
		now,
	)
}

// expectActor expects the kind of the actor read.
func (m *mocks) expectActor(id types.IDV7, kind repository.UserKind) {
	m.write.ExpectQuery("-- name: SelectIntegrationActorKind").WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{"kind"}).AddRow(kind))
}

// expectSeesProject expects whether the bot sees the project read.
func (m *mocks) expectSeesProject(c sourceCase, r row, sees bool) {
	m.write.ExpectQuery("-- name: IntegrationBotSeesProject").WithArgs(c.project, c.ws, r.bot).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(sees))
}

// expectTask expects the task read, assigned to assignee.
func (m *mocks) expectTask(c sourceCase, assignee types.NullIDV7) {
	now := time.Now()
	m.write.ExpectQuery("-- name: SelectIntegrationTask").WithArgs(c.task).
		WillReturnRows(pgxmock.NewRows(taskColumns).AddRow(
			c.task, c.project, int64(42), types.NullIDV7{}, "Write the notes", assignee, types.NullIDV7{},
			types.NullIDV7{}, pgtype.Int4{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, false, pgtype.Timestamptz{},
			types.NewNullIDV7FromIDV7(&c.actor), now, now,
		))
}

// manifestWith is the test manifest asking for events, with scopes.
func manifestWith(scopes []integrations.Scope, events ...integrations.Event) integrations.Manifest {
	m := testManifest()
	m.Scopes = scopes
	m.Events = events
	return m
}

func Test_Instance_HandleSource(t *testing.T) {
	tasksRead := []integrations.Scope{integrations.ScopeTasksRead}

	t.Run("a task created, as its payload", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, testManifest())
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c, r, true)
		m.expectTask(c, types.NullIDV7{})
		var p integrations.Payload
		m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: InsertIntegrationEvent").
			WithArgs(r.id, c.ws, "task.created", payloadArg{&p}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
		m.expectAnnounced(r, nil)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.created")))

		assert.Equal(t, integrations.EventTaskCreated, p.Type)
		assert.Equal(t, r.id, p.Integration)
		assert.Equal(t, c.ws, p.Workspace)
		assert.True(t, p.Time.Equal(c.at), "the change's time")
		assert.Equal(t, &integrations.Actor{ID: c.actor, Kind: integrations.ActorPerson}, p.Actor)
		var task integrations.TaskObject
		require.NoError(t, json.Unmarshal(p.Object, &task))
		assert.Equal(t, c.task, task.ID)
		assert.Equal(t, c.project, task.Project)
		assert.Equal(t, int64(42), task.Number)
		assert.Equal(t, "Write the notes", task.Name)
	})

	t.Run("not asked for by the manifest", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, testManifest())
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.deleted")))
	})

	t.Run("without the read scope", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, manifestWith(tasksRead, integrations.EventMessageCreated))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "message.created")))
	})

	t.Run("integrations off in the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, testManifest())
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(true, nil).Once()
		m.plans.On("Entitlements", mock.Anything, c.ws).Return(plans.NewEntitlements(nil), nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, c.ws, integrations.WorkspaceEnabled).Return(false, nil).Once()
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.created")))
	})

	t.Run("the bot's own change", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, testManifest())
		c.actor = r.bot
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindBot)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.created")))
	})

	t.Run("a private project the bot is not in", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, testManifest())
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c, r, false)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.created")))
	})

	t.Run("a task assigned to the bot", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, manifestWith(tasksRead, integrations.EventTaskAssigned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c, r, true)
		m.expectTask(c, types.NewNullIDV7FromIDV7(&r.bot))
		m.expectStoreEvent(r, integrations.EventTaskAssigned)
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.updated", "assignee")))
	})

	t.Run("a task updated otherwise does not assign it", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(c.ws, manifestWith(tasksRead, integrations.EventTaskAssigned))
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c, r, true)
		m.expectTask(c, types.NewNullIDV7FromIDV7(&r.bot))
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.updated", "status")))
	})

	t.Run("an action used is told to its bot only", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		chatsRead := []integrations.Scope{integrations.ScopeChatsRead}
		r := newRow(c.ws, manifestWith(chatsRead, integrations.EventMessageAction))
		other := newRow(c.ws, manifestWith(chatsRead, integrations.EventMessageAction))
		tx := tx(t, m)
		m.expectListening(c.ws, other, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.write.ExpectQuery("-- name: IntegrationBotSeesChat").WithArgs(r.bot, c.ws, c.project).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
		var p integrations.Payload
		m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: InsertIntegrationEvent").
			WithArgs(r.id, c.ws, "message.action", payloadArg{&p}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
		m.expectAnnounced(r, nil)
		env, err := messages.NewEnvelope(string(broker.ChannelNormal), &messages.IntegrationSource{
			WorkspaceID: c.ws, Event: "message.action", ActorID: types.NewNullIDV7FromIDV7(&c.actor),
			ScopeID: types.NewNullIDV7FromIDV7(&c.project), ObjectID: c.task, Users: []types.IDV7{r.bot},
			Data: []byte(`{"key":"done"}`), At: c.at,
		}, types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, i.HandleSource(t.Context(), tx, env))
		assert.JSONEq(t, `{"key":"done"}`, string(p.Object))
		assert.Equal(t, c.actor, p.Actor.ID)
	})

	t.Run("an encrypted chat is never heard", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(
			c.ws,
			manifestWith([]integrations.Scope{integrations.ScopeChatsRead}, integrations.EventMessageCreated),
		)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		// The query leaves private (encrypted) chats out.
		m.write.ExpectQuery("-- name: IntegrationBotSeesChat").WithArgs(r.bot, c.ws, c.project).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "message.created")))
	})

	t.Run("a page the bot may not view", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(
			c.ws,
			manifestWith([]integrations.Scope{integrations.ScopePagesRead}, integrations.EventPageCreated),
		)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.pages.On("PageForBot", mock.Anything, tx, c.ws, r.bot, c.task).
			Return(integrations.PageObject{}, false, nil).Once()
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "page.created")))
	})

	t.Run("a page saved, read in the handler's transaction", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(
			c.ws,
			manifestWith([]integrations.Scope{integrations.ScopePagesRead}, integrations.EventPageUpdated),
		)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.pages.On("PageForBot", mock.Anything, tx, c.ws, r.bot, c.task).
			Return(integrations.PageObject{ID: c.task, Name: "Notes"}, true, nil).Once()
		var p integrations.Payload
		m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: InsertIntegrationEvent").
			WithArgs(r.id, c.ws, "page.updated", payloadArg{&p}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
		m.expectAnnounced(r, nil)
		env, err := messages.NewEnvelope(string(broker.ChannelNormal), &messages.IntegrationSource{
			WorkspaceID: c.ws, Event: "page.updated", ActorID: types.NewNullIDV7FromIDV7(&c.actor),
			ObjectID: c.task, Changes: []string{"content"}, Data: []byte(`{"version":3}`), At: c.at,
		}, types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, i.HandleSource(t.Context(), tx, env))

		var page integrations.PageObject
		require.NoError(t, json.Unmarshal(p.Object, &page))
		assert.Equal(t, "Notes", page.Name)
		assert.Equal(t, new(int32(3)), page.Version)
		assert.Equal(t, []string{"content"}, p.Changes)
	})

	t.Run("a page approved by a guest: no actor", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(
			c.ws,
			manifestWith([]integrations.Scope{integrations.ScopePagesRead}, integrations.EventPageApproved),
		)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.pages.On("PageForBot", mock.Anything, tx, c.ws, r.bot, c.task).
			Return(integrations.PageObject{ID: c.task, Name: "Notes"}, true, nil).Once()
		var p integrations.Payload
		m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: InsertIntegrationEvent").
			WithArgs(r.id, c.ws, "page.approved", payloadArg{&p}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
		m.expectAnnounced(r, nil)
		approval := `{"version":3,"user":null,"guest":{"id":"x","name":"Cleo"},"note":null}`
		env, err := messages.NewEnvelope(string(broker.ChannelNormal), &messages.IntegrationSource{
			WorkspaceID: c.ws, Event: "page.approved", ObjectID: c.task, At: c.at,
			Data: []byte(`{"approval":` + approval + `}`),
		}, types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, i.HandleSource(t.Context(), tx, env))

		var got integrations.PageApprovalObject
		require.NoError(t, json.Unmarshal(p.Object, &got))
		assert.Equal(t, "Notes", got.Page.Name)
		assert.JSONEq(t, approval, string(got.Approval))
		assert.Nil(t, p.Actor)
	})

	t.Run("a calendar event the bot does not see", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := newRow(
			c.ws,
			manifestWith([]integrations.Scope{integrations.ScopeCalendarsRead}, integrations.EventEventCreated),
		)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.calendarEvents.On("EventForBot", mock.Anything, tx, c.ws, r.bot, c.task).
			Return(integrations.CalendarEventObject{}, false, nil).Once()
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "event.created")))
	})

	t.Run("past the backlog, the oldest deliveries are dropped", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := withHook(c.ws)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c, r, true)
		m.expectTask(c, types.NullIDV7{})
		id := types.NewIDV7Random()
		env := c.envelope(t, "task.created")
		m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		// The message's id stores the event once.
		m.write.ExpectQuery("-- name: InsertIntegrationEvent").
			WithArgs(r.id, c.ws, "task.created", pgxmock.AnyArg(), types.NewNullIDV7FromIDV7(&env.ID)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
		// Its sockets hear of it too: the webhook is not the only channel.
		m.expectAnnounced(r, &id)
		m.write.ExpectExec("-- name: InsertIntegrationDelivery").WithArgs(id, r.id).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.workspaceSettings.On("Int", mock.Anything, c.ws, integrations.WorkspaceWebhookBacklog).
			Return(int64(5), nil).Once()
		m.write.ExpectExec("-- name: DropIntegrationBacklog").WithArgs(r.id, int32(5)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 3))
		require.NoError(t, i.HandleSource(t.Context(), tx, env))
	})

	t.Run("the same message handled again stores nothing more", func(t *testing.T) {
		i, m := getInstance(t)
		c := newSourceCase()
		r := withHook(c.ws)
		tx := tx(t, m)
		m.expectListening(c.ws, r)
		m.expectAvailable(c.ws)
		m.expectActor(c.actor, repository.UserKindPerson)
		m.expectSeesProject(c, r, true)
		m.expectTask(c, types.NullIDV7{})
		m.write.ExpectExec("-- name: LockIntegrationForEvents").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: InsertIntegrationEvent").
			WithArgs(r.id, c.ws, "task.created", pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		require.NoError(t, i.HandleSource(t.Context(), tx, c.envelope(t, "task.created")))
	})
}
