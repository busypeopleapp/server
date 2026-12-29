package chats_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// topicFixture is a task of a project with its topic.
type topicFixture struct {
	ws, project, task types.IDV7
	topic             testChat
	creator, assignee types.IDV7
}

func newTopicFixture() topicFixture {
	f := topicFixture{
		ws: types.NewIDV7Random(), project: types.NewIDV7Random(), task: types.NewIDV7Random(),
		creator: types.NewIDV7Random(), assignee: types.NewIDV7Random(),
	}
	f.topic = testChat{ws: f.ws, id: types.NewIDV7Random(), kind: repository.ChatKindTopic, number: new(int64(12)),
		visibility: repository.ChatVisibilityClosed, name: "#12 Ship it"}
	return f
}

func (f topicFixture) taskRow(completed bool) projects.Task {
	t := projects.Task{
		ID: f.task, Number: 12, Project: f.project, Name: "Ship it",
		CreatedBy: types.NewNullIDV7FromIDV7(&f.creator), Assignee: types.NewNullIDV7FromIDV7(&f.assignee),
	}
	if completed {
		now := time.Now()
		t.CompletedAt = &now
	}
	return t
}

// expectProject expects the task's project: private or not, with the
// given admins.
func (f topicFixture) expectProject(t *testing.T, m *mocks, private bool, admins ...types.IDV7) *projectsMocks.Project {
	t.Helper()
	p := projectsMocks.NewProject(t)
	p.On("Workspace").Return(f.ws).Maybe()
	p.On("Private").Return(private).Maybe()
	p.On("IsAdmin", mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, u types.IDV7, _ ...pgxTx) bool {
			return slices.Contains(admins, u)
		}, nil).
		Maybe()
	m.projects.On("Get", mock.Anything, f.project, mock.Anything).Return(p, nil).Maybe()
	m.projects.On("Get", mock.Anything, f.project).Return(p, nil).Maybe()
	return p
}

// topicRows is the topic row, with its last synced assignee.
func (f topicFixture) topicRows(
	conn pgxmock.PgxConnIface,
	state repository.ChatState,
	assignee *types.IDV7,
) *pgxmock.Rows {
	values := f.topic.values()
	values[4] = state
	values[8] = db.FromString(chats.SubjectTask)
	values[9] = types.NewNullIDV7FromIDV7(&f.task)
	values[10] = pgtype.Text{}
	sync := []byte(`{}`)
	if assignee != nil {
		sync = []byte(`{"assignee":"` + assignee.String() + `"}`)
	}
	values[18] = sync
	return conn.NewRows(chatColumns).AddRow(values...)
}

func TestInstance_OpenTopic(t *testing.T) {
	t.Run("a task of a private project the actor is not in does not exist", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		me := types.NewIDV7Random()
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		p := f.expectProject(t, m, true)
		p.On("IsMember", mock.Anything, me).Return(false, nil).Once()
		_, err := i.OpenTopic(t.Context(), f.ws, f.task, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrNoSuchTask)
	})

	t.Run("a task of another workspace does not exist", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		f.expectProject(t, m, false)
		_, err := i.OpenTopic(t.Context(), types.NewIDV7Random(), f.task, chats.Actor{User: f.creator})
		require.ErrorIs(t, err, chats.ErrNoSuchTask)
	})

	t.Run("the first opening creates it with the creator, the assignee and the caller", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		me := types.NewIDV7Random()
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		f.expectProject(t, m, false, f.creator)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertTopic").
			WithArgs(f.ws, repository.ChatStateOpen, "#12 Ship it", types.NewNullIDV7FromIDV7(&me), chats.SubjectTask,
				f.task, []byte(`{"assignee":"`+f.assignee.String()+`"}`), db.FromInt8(12)).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateOpen, &f.assignee))
		// The project admin joins as a topic admin.
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(f.ws, f.topic.id, repository.ChatMemberRoleAdmin, []types.IDV7{f.creator}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(f.creator))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(f.ws, f.topic.id, repository.ChatMemberRoleMember, []types.IDV7{me, f.assignee}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me).AddRow(f.assignee))
		expectEvent(m, f.topic, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		expectGet(m, f.topic, me, repository.ChatMemberRoleMember, 3)

		out, err := i.OpenTopic(t.Context(), f.ws, f.task, chats.Actor{User: me})
		require.NoError(t, err)
		assert.Equal(t, f.topic.id, out.ID)
		assert.Equal(t, new(int64(12)), out.SubjectNumber)
	})

	t.Run("an existing topic gains the caller", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		me := types.NewIDV7Random()
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		f.expectProject(t, m, false)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertTopic").WithArgs(anyArgs(8)...).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectTopicForUpdate").WithArgs(f.ws, chats.SubjectTask, f.task).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateOpen, &f.assignee))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(f.ws, f.topic.id, repository.ChatMemberRoleMember, []types.IDV7{me}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		expectEvent(m, f.topic, 7, chats.EventMemberJoined)
		expectSystemMessage(m, f.topic, 8, chats.SystemMemberJoined)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		expectGet(m, f.topic, me, repository.ChatMemberRoleMember, 3)

		_, err := i.OpenTopic(t.Context(), f.ws, f.task, chats.Actor{User: me})
		require.NoError(t, err)
	})
}

func TestInstance_SyncTopic(t *testing.T) {
	t.Run("a task without topic, or gone, changes nothing", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		m.projects.On("GetTask", mock.Anything, f.task).Return(projects.Task{}, projects.ErrNoSuchTask).Once()
		require.NoError(t, i.SyncTopic(t.Context(), f.task))

		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		f.expectProject(t, m, false)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTopicForUpdate").WithArgs(f.ws, chats.SubjectTask, f.task).
			WillReturnError(errNoRows)
		m.write.ExpectRollback()
		require.NoError(t, i.SyncTopic(t.Context(), f.task))
	})

	t.Run("a completed task closes its topic", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(true), nil).Once()
		f.expectProject(t, m, false)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTopicForUpdate").WithArgs(f.ws, chats.SubjectTask, f.task).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateOpen, &f.assignee))
		m.write.ExpectQuery("-- name: UpdateTopicSync").
			WithArgs("#12 Ship it", repository.ChatStateClosed, pgxmock.AnyArg(), f.ws, f.topic.id).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateClosed, &f.assignee))
		expectEvent(m, f.topic, 4, chats.EventChatUpdated)
		expectSystemMessage(m, f.topic, 5, chats.SystemTopicClosed)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.SyncTopic(t.Context(), f.task))
	})

	t.Run("a new assignee joins; nothing else changed", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		previous := types.NewIDV7Random()
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		f.expectProject(t, m, false)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTopicForUpdate").WithArgs(f.ws, chats.SubjectTask, f.task).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateOpen, &previous))
		m.write.ExpectQuery("-- name: UpdateTopicSync").
			WithArgs("#12 Ship it", repository.ChatStateOpen, []byte(`{"assignee":"`+f.assignee.String()+`"}`),
				f.ws, f.topic.id).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateOpen, &f.assignee))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(f.ws, f.topic.id, repository.ChatMemberRoleMember, []types.IDV7{f.assignee}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(f.assignee))
		expectEvent(m, f.topic, 4, chats.EventMemberJoined)
		expectSystemMessage(m, f.topic, 5, chats.SystemMembersAdded)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.SyncTopic(t.Context(), f.task))
	})

	t.Run("an unchanged task, whose assignee left the topic, changes nothing", func(t *testing.T) {
		f := newTopicFixture()
		i, m := getInstance(t)
		m.projects.On("GetTask", mock.Anything, f.task).Return(f.taskRow(false), nil).Once()
		f.expectProject(t, m, false)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTopicForUpdate").WithArgs(f.ws, chats.SubjectTask, f.task).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateOpen, &f.assignee))
		m.write.ExpectCommit()
		require.NoError(t, i.SyncTopic(t.Context(), f.task))
	})
}

func TestInstance_TopicHandlers(t *testing.T) {
	f := newTopicFixture()
	i, m := getInstance(t)
	handlers := map[messages.Type]broker.MessageHandler{}
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
		Run(func(a mock.Arguments) {
			t, _ := a.Get(2).(messages.Type)
			handlers[t], _ = a.Get(3).(broker.MessageHandler)
		}).Return(nil)
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.realtime.On("HandleClientFrames", mock.Anything, mock.Anything).Return()
	m.realtime.On("RemoveClientFrames", mock.Anything).Return().Maybe()
	m.realtime.On("SetWatchChecker", mock.Anything).Return().Maybe()
	m.realtime.On("Watchers", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.settings.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(12), assert.AnError).Maybe()
	require.NoError(t, i.Start())
	t.Cleanup(i.Stop)
	// The topic handlers, the identity one of private chats, the three
	// workspace membership ones, and those of the calls: devices lost by the
	// SFU, out of call hours, SFU gone, bots reached or lost, audio refused.
	require.Len(t, handlers, 18)

	envelope := func(msg messages.Message) *messages.Envelope {
		env, err := messages.NewEnvelope(broker.ChannelNormal.String(), msg, types.NullIDV7{})
		require.NoError(t, err)
		return env
	}
	// brokerTx is the transaction the broker runs handlers in: they neither
	// commit it nor flush their events, the outbox sends them.
	brokerTx := func(t *testing.T) pgxTx {
		t.Helper()
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		return tx
	}
	// expectEventInTx expects a change log entry published in the broker's
	// transaction.
	expectEventInTx := func(seq int64, eventType string) {
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(f.ws, f.topic.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(seq))
		m.write.ExpectQuery("-- name: InsertChatEvent").
			WithArgs(f.ws, f.topic.id, seq, eventType, pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
				AddRow(f.ws, types.NewIDV7Random(), f.topic.id, seq, eventType, []byte("{}"), []types.IDV7(nil), time.Now()),
			)
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
			e, ok := msg.(*messages.ChatEvent)
			return ok && e.EventType == eventType && e.Seq == seq
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
	}

	t.Run("a deleted project archives its orphan topics", func(t *testing.T) {
		tx := brokerTx(t)
		m.write.ExpectQuery("-- name: ArchiveOrphanTopics").WithArgs(f.ws).
			WillReturnRows(f.topicRows(m.write, repository.ChatStateArchived, nil))
		expectEventInTx(9, chats.EventChatUpdated)
		expectSystemMessage(m, f.topic, 10, chats.SystemChatArchived)
		require.NoError(t, handlers[messages.TypeProjectDeleted](t.Context(), tx,
			envelope(messages.NewProjectDeleted(f.project, f.ws))))
	})

	t.Run("leaving the project leaves its topics", func(t *testing.T) {
		user := types.NewIDV7Random()
		f.expectProject(t, m, false)
		tx := brokerTx(t)
		m.write.ExpectQuery("-- name: SelectProjectTopicsOfMember").WithArgs(user, f.ws, f.project).
			WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(f.topic.id))
		m.write.ExpectQuery("-- name: SelectChatForUpdate").
			WithArgs(f.ws, f.topic.id).
			WillReturnRows(f.topic.rows(m.write))
		m.write.ExpectExec("-- name: DeleteChatMember").WithArgs(f.ws, f.topic.id, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectEventInTx(11, chats.EventMemberLeft)
		expectSystemMessage(m, f.topic, 12, chats.SystemMemberRemoved)
		require.NoError(t, handlers[messages.TypeProjectRemovedMember](t.Context(), tx,
			envelope(messages.NewProjectRemovedMember(f.project, user))))
	})

	t.Run("a new project admin administers its topics", func(t *testing.T) {
		user := types.NewIDV7Random()
		tx := brokerTx(t)
		m.write.ExpectQuery("-- name: UpdateProjectTopicsRole").
			WithArgs(repository.ChatMemberRoleAdmin, user, f.ws, f.project).
			WillReturnRows(m.write.NewRows([]string{"chat"}).AddRow(f.topic.id))
		expectEventInTx(13, chats.EventMemberUpdated)
		require.NoError(t, handlers[messages.TypeProjectGrantAdmin](t.Context(), tx,
			envelope(messages.NewProjectGrantAdmin(f.project, user))))
	})

	t.Run("a task change syncs its topic", func(t *testing.T) {
		m.projects.On("GetTask", mock.Anything, f.task, mock.Anything).
			Return(projects.Task{}, projects.ErrNoSuchTask).
			Once()
		require.NoError(t, handlers[messages.TypeTaskCompleted](t.Context(), brokerTx(t),
			envelope(messages.NewTaskCompleted(f.task, f.project, true))))
	})
}
