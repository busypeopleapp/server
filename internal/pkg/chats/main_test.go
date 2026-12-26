package chats_test

import (
	"cmp"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	chatsMocks "busypeople.tech/server/testhelpers/mocks/internals/chats"
)

// labelKind is the label of the kind of a message or chat in metrics.
const labelKind = "kind"

type mocks struct {
	adminLogs         *chatsMocks.AdminLogs
	broker            *chatsMocks.Broker
	callBots          *chatsMocks.CallBots
	callNodes         *chatsMocks.CallNodes
	documents         *chatsMocks.Documents
	files             *chatsMocks.Files
	integrations      *chatsMocks.IntegrationEvents
	mailing           *chatsMocks.Mailing
	notifications     *chatsMocks.Notifications
	users             *chatsMocks.Users
	projects          *chatsMocks.Projects
	plans             *chatsMocks.Plans
	read              pgxmock.PgxConnIface
	realtime          *chatsMocks.Realtime
	settings          *chatsMocks.Settings
	workspaceSettings *chatsMocks.WorkspaceSettings
	// locale is the workspaces' default language, en_US when empty.
	locale     string
	workspaces *chatsMocks.Workspaces
	workHours  *chatsMocks.WorkHours
	write      pgxmock.PgxConnIface
	// chatsOff turns the workspace setting chats.enabled off.
	chatsOff bool
}

func getInstance(t testing.TB) (*chats.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	i, m := getInstanceWithDB(t, dbDriver)
	m.read, m.write = read, write
	return i, m
}

// getInstanceWithDB is getInstance on a given database.
func getInstanceWithDB(t testing.TB, dbDriver db.Handler) (*chats.Instance, *mocks) {
	t.Helper()
	m := &mocks{
		adminLogs:         chatsMocks.NewAdminLogs(t),
		broker:            chatsMocks.NewBroker(t),
		callBots:          chatsMocks.NewCallBots(t),
		callNodes:         chatsMocks.NewCallNodes(t),
		documents:         chatsMocks.NewDocuments(t),
		files:             chatsMocks.NewFiles(t),
		integrations:      chatsMocks.NewIntegrationEvents(t),
		mailing:           chatsMocks.NewMailing(t),
		notifications:     chatsMocks.NewNotifications(t),
		users:             chatsMocks.NewUsers(t),
		projects:          chatsMocks.NewProjects(t),
		plans:             chatsMocks.NewPlans(t),
		realtime:          chatsMocks.NewRealtime(t),
		settings:          chatsMocks.NewSettings(t),
		workspaceSettings: chatsMocks.NewWorkspaceSettings(t),
		workspaces:        chatsMocks.NewWorkspaces(t),
		workHours:         chatsMocks.NewWorkHours(t),
	}
	// Integration changes are tested where they are published.
	m.integrations.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	m.notifications.On("RegisterDescriber", chats.NotificationBotNotJoined, mock.Anything).Return().Maybe()
	// Working hours restrict nothing unless a test says otherwise.
	m.workHours.On("Check", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	// Chats are on unless a test sets chatsOff.
	// Nicknames are used unless a test says otherwise.
	m.workspaceSettings.On("Bool", mock.Anything, mock.Anything, workspacesettings.UseNicknames).
		Return(true, nil).
		Maybe()
	m.workspaceSettings.EXPECT().Bool(mock.Anything, mock.Anything, chats.WorkspaceEnabled).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (bool, error) {
			return !m.chatsOff, nil
		}).Maybe()
	m.workspaceSettings.EXPECT().String(mock.Anything, mock.Anything, workspacesettings.DefaultLocale).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (string, error) {
			return cmp.Or(m.locale, "en_US"), nil
		}).Maybe()
	i := chats.New(
		m.settings,
		m.workspaceSettings,
		m.workspaces,
		m.broker,
		m.realtime,
		m.adminLogs,
		m.plans,
		m.files,
		m.projects,
		m.mailing,
		m.users,
		m.workHours,
		m.integrations,
		m.callNodes,
		m.callBots,
		m.notifications,
		m.documents,
		dbDriver,
		zap.NewNop(),
	)
	return i, m
}

var (
	chatColumns = []string{
		"workspace", "id", "kind", "visibility", "state", "name", "description", "created_by",
		"subject_type", "subject_id", "direct_key", "members_can_invite", "last_seq", "last_message_at",
		"messages_count", "mls_epoch", "created_at", "updated_at", "subject_sync", "subject_number", "is_default",
		"mls_generation",
	}
	chatCountColumns = append(append([]string{}, chatColumns...), "members_count")
	memberColumns    = []string{
		"workspace", "chat", "user", "role", "joined_at", "last_read_seq", "notify", "muted_until", "hidden",
		"mls_pending", "muted",
	}
)

// testChat describes a chat row for the mocks.
type testChat struct {
	ws, id     types.IDV7
	kind       repository.ChatKind
	visibility repository.ChatVisibility
	state      repository.ChatState
	name       string
	invite     bool
	// epoch is a private chat's MLS epoch.
	epoch *int64
	// generation is a private chat's MLS group generation.
	generation int64
	// number is a task topic's task number.
	number *int64
	// isDefault makes it the workspace's default channel.
	isDefault bool
	// directKey is a direct chat's key, "a:b" when empty.
	directKey string
}

func (c testChat) values() []any {
	now := time.Now()
	directKey := pgtype.Text{}
	if c.kind == repository.ChatKindDirect {
		directKey = db.FromString("a:b")
		if c.directKey != "" {
			directKey = db.FromString(c.directKey)
		}
	}
	state := c.state
	if state == "" {
		state = repository.ChatStateOpen
	}
	return []any{
		c.ws, c.id, c.kind, c.visibility, state, db.NullString(c.name), pgtype.Text{}, types.NullIDV7{},
		pgtype.Text{}, types.NullIDV7{}, directKey, c.invite, int64(0), pgtype.Timestamptz{},
		int64(0), db.FromInt8PTR(c.epoch), now, now, []byte(nil), db.FromInt8PTR(c.number), c.isDefault,
		c.generation,
	}
}

func (c testChat) rows(conn pgxmock.PgxConnIface) *pgxmock.Rows {
	return conn.NewRows(chatColumns).AddRow(c.values()...)
}

func (c testChat) countRows(conn pgxmock.PgxConnIface, members int64) *pgxmock.Rows {
	return conn.NewRows(chatCountColumns).AddRow(append(c.values(), members)...)
}

func memberRows(conn pgxmock.PgxConnIface, ws, chat, user types.IDV7, role repository.ChatMemberRole) *pgxmock.Rows {
	return conn.NewRows(memberColumns).
		AddRow(ws, chat, user, role, time.Now(), int64(0), repository.ChatNotifyAll, pgtype.Timestamptz{}, false, false, false)
}

// pendingRows is a pending member of a private chat.
func pendingRows(conn pgxmock.PgxConnIface, ws, chat, user types.IDV7) *pgxmock.Rows {
	return conn.NewRows(memberColumns).AddRow(ws, chat, user, repository.ChatMemberRoleMember, time.Now(), int64(0),
		repository.ChatNotifyAll, pgtype.Timestamptz{}, false, true, false)
}

// expectLock expects the chat lock and the actor's membership lookup
// (`role` empty: not a member).
func expectLock(m *mocks, c testChat, actor types.IDV7, role repository.ChatMemberRole) {
	m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(c.ws, c.id).WillReturnRows(c.rows(m.write))
	expectMembership(m.write, c, actor, role)
}

func expectMembership(conn pgxmock.PgxConnIface, c testChat, user types.IDV7, role repository.ChatMemberRole) {
	exp := conn.ExpectQuery("-- name: SelectChatMember :one").WithArgs(c.ws, c.id, user)
	if role == "" {
		exp.WillReturnError(errNoRows)
		return
	}
	exp.WillReturnRows(memberRows(conn, c.ws, c.id, user, role))
}

// expectGet expects the read of a chat and the actor's membership.
func expectGet(m *mocks, c testChat, actor types.IDV7, role repository.ChatMemberRole, members int64) {
	m.read.ExpectQuery("-- name: SelectChat :one").WithArgs(c.ws, c.id).WillReturnRows(c.countRows(m.read, members))
	expectMembership(m.read, c, actor, role)
}

// expectBanned expects the ban check of a user reading a public channel
// they are not a member of.
func expectBanned(m *mocks, c testChat, user types.IDV7, banned bool) {
	m.read.ExpectQuery("-- name: IsChatBanned").WithArgs(c.ws, c.id, user).
		WillReturnRows(m.read.NewRows([]string{"exists"}).AddRow(banned))
}

// expectEvent expects one change log entry and its publication.
func expectEvent(m *mocks, c testChat, seq int64, eventType string) {
	m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(c.ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(seq))
	m.write.ExpectQuery("-- name: InsertChatEvent").
		WithArgs(c.ws, c.id, seq, eventType, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
			AddRow(c.ws, types.NewIDV7Random(), c.id, seq, eventType, []byte("{}"), []types.IDV7(nil), time.Now()))
	m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Once()
}

// expectSystemMessage expects a system message: its seq, row, change log
// entry and publication.
func expectSystemMessage(m *mocks, c testChat, seq int64, event string) {
	m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(c.ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(seq))
	args := make([]any, 15)
	for j := range args[:13] {
		args[j] = pgxmock.AnyArg()
	}
	args[13], args[14] = types.NullIDV7{}, pgtype.Text{}
	payload := []byte(`{"event":"` + event + `"}`)
	m.write.ExpectQuery("-- name: InsertChatMessage :one").WithArgs(args...).
		WillReturnRows(testMessage{ws: c.ws, chat: c.id, seq: seq, kind: repository.ChatMessageKindSystem,
			payload: payload}.rows(m.write))
	m.write.ExpectQuery("-- name: InsertChatEvent").
		WithArgs(c.ws, c.id, seq, chats.EventMessageCreated, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
			AddRow(c.ws, types.NewIDV7Random(), c.id, seq, chats.EventMessageCreated, []byte("{}"), []types.IDV7(nil), time.Now()),
		)
	m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
		e, ok := msg.(*messages.ChatEvent)
		return ok && e.EventType == chats.EventMessageCreated && strings.Contains(string(e.Data), event)
	}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

// testMessage describes a message row for the mocks.
type testMessage struct {
	ws, id, chat types.IDV7
	seq          int64
	author       *types.IDV7
	kind         repository.ChatMessageKind
	body         string
	payload      []byte
	threadRoot   *types.IDV7
	replies      int32
	deleted      bool
	ciphertext   []byte
	epoch        *int64
	// generation defaults to 0 with an epoch.
	generation *int64
	mentions   []types.IDV7
}

var messageColumns = []string{
	"workspace", "id", "chat", "seq", "author", "kind", "body", "mentions", "mention_channel", "mention_here",
	"payload", "ciphertext", "epoch", "thread_root", "reply_to", "thread_replies_count", "thread_last_reply_at",
	"edited_at", "deleted_at", "deleted_by", "created_at", "mls_generation", "via_app", "via_app_name",
}

func (tm testMessage) values() []any {
	id := tm.id
	if id.Zero() {
		id = types.NewIDV7Random()
	}
	kind := tm.kind
	if kind == "" {
		kind = repository.ChatMessageKindText
	}
	deletedAt := pgtype.Timestamptz{}
	if tm.deleted {
		deletedAt = db.FromTime(time.Now())
	}
	generation := tm.generation
	if generation == nil && tm.epoch != nil {
		generation = new(int64(0))
	}
	mentions := tm.mentions
	if mentions == nil {
		mentions = []types.IDV7{}
	}
	return []any{
		tm.ws, id, tm.chat, tm.seq, types.NewNullIDV7FromIDV7(tm.author), kind, db.NullString(tm.body),
		mentions, false, false, tm.payload, tm.ciphertext, db.FromInt8PTR(tm.epoch),
		types.NewNullIDV7FromIDV7(tm.threadRoot), types.NullIDV7{}, tm.replies, pgtype.Timestamptz{},
		pgtype.Timestamptz{}, deletedAt, types.NullIDV7{}, time.Now(), db.FromInt8PTR(generation),
		types.NullIDV7{}, pgtype.Text{},
	}
}

func (tm testMessage) rows(conn pgxmock.PgxConnIface) *pgxmock.Rows {
	return conn.NewRows(messageColumns).AddRow(tm.values()...)
}

// expectFlush expects the flush of `n` published events after commit.
func expectFlush(m *mocks, n int) {
	args := []any{mock.Anything}
	for range n {
		args = append(args, mock.Anything)
	}
	m.broker.On("Flush", args...).Return().Once()
}

var (
	errNoRows          = pgx.ErrNoRows
	errUniqueViolation = &pgconn.PgError{Code: "23505"}
)

type pgxTx = pgx.Tx
