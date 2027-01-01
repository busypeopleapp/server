package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// botDirect is a workspace with a bot, two people, and the bot's direct
// chat with each of them, on real SQL.
type botDirect struct {
	*chats.Instance

	t        *testing.T
	db       db.Handler
	ws       types.IDV7
	bot      types.IDV7
	ada, bob types.IDV7
	// withAda and withBob are the bot's direct chats, pair is Ada and Bob's.
	withAda, withBob, pair types.IDV7
	// onEvent is called with each event told to a chat, unless nil.
	onEvent func(*messages.ChatEvent)
	// updated are the chats whose members were told of a change.
	updated []types.IDV7
}

func newBotDirect(t *testing.T) *botDirect {
	t.Helper()
	f, _ := newBotDirectMocks(t)
	return f
}

func newBotDirectMocks(t *testing.T) (*botDirect, *mocks) {
	t.Helper()
	tx := testhelpers.RealDBTx(t)
	handler := db.NewDB(tx, tx)
	i, m := getInstanceWithDB(t, handler)
	f := &botDirect{Instance: i, t: t, db: handler, ws: types.NewIDV7Random(), bot: types.NewIDV7Random(),
		ada: types.NewIDV7Random(), bob: types.NewIDV7Random()}
	f.exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, f.ws, f.ws.String())
	for id, kind := range map[types.IDV7]string{f.bot: "bot", f.ada: "person", f.bob: "person"} {
		f.exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, $3)`,
			id, id.String()+"@busy.test", kind)
		f.exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, id, f.ws)
	}
	f.withAda, f.withBob, f.pair = f.direct(f.bot, f.ada), f.direct(f.bot, f.bob), f.direct(f.ada, f.bob)

	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			msg, ok := args.Get(2).(*messages.ChatEvent)
			if ok && msg.EventType == chats.EventChatUpdated {
				f.updated = append(f.updated, msg.ChatID)
			}
			if ok && f.onEvent != nil {
				f.onEvent(msg)
			}
		}).Return(types.NewIDV7Random(), nil).Maybe()
	m.broker.On("Flush", mock.Anything, mock.Anything).Return().Maybe()
	m.broker.On("Flush", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.broker.On("Flush", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.workspaces.On("Get", mock.Anything, f.ws).Return(testhelpers.GetTestWorkspace(t), nil).Maybe()
	m.workspaceSettings.On("Int", mock.Anything, f.ws, chats.WorkspaceMessageMaxLength).Return(int64(4000), nil).Maybe()
	return f, m
}

func (f *botDirect) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.db.Write().GetConn().Exec(f.t.Context(), sql, args...)
	require.NoError(f.t, err, sql)
}

func (f *botDirect) direct(a, b types.IDV7) types.IDV7 {
	f.t.Helper()
	id := types.NewIDV7Random()
	f.exec(`INSERT INTO chats (id, workspace, kind, visibility, direct_key) VALUES ($1, $2, 'direct', 'closed', $3)`,
		id, f.ws, a.String()+":"+b.String())
	for _, u := range []types.IDV7{a, b} {
		f.exec(`INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, f.ws, id, u)
	}
	return id
}

// member sets whether a user is an active member, as the workspace does
// before it publishes the event.
func (f *botDirect) member(user types.IDV7, active bool) {
	f.t.Helper()
	f.exec(`UPDATE users_workspaces SET active = $3 WHERE workspace = $1 AND "user" = $2`, f.ws, user, active)
}

func (f *botDirect) onLeft(user types.IDV7) {
	f.t.Helper()
	require.NoError(f.t, f.OnWorkspaceMemberChanged(f.t.Context(), f.ws, user, false))
}

func (f *botDirect) onBotAdded() {
	f.t.Helper()
	require.NoError(f.t, f.OnWorkspaceBotAdded(f.t.Context(), f.ws, f.bot))
}

func (f *botDirect) state(chat types.IDV7) repository.ChatState {
	f.t.Helper()
	var s repository.ChatState
	require.NoError(f.t, f.db.Write().GetConn().QueryRow(f.t.Context(),
		`SELECT state FROM chats WHERE workspace = $1 AND id = $2`, f.ws, chat).Scan(&s))
	return s
}

// told returns the chats whose members were told of a change since the
// last call.
func (f *botDirect) told() []types.IDV7 {
	out := f.updated
	f.updated = nil
	return out
}

// post posts a message of the bot in its direct chat with Ada.
func (f *botDirect) post() error {
	_, err := f.Send(f.t.Context(), f.ws, f.withAda, chats.SendParams{
		ID: types.NewIDV7Random(), Body: "Hello", Actor: chats.Actor{User: f.bot, Bot: true},
	})
	return err
}

func Test_BotBack_SQL(t *testing.T) {
	const open, closed = repository.ChatStateOpen, repository.ChatStateClosed

	t.Run("removed, its direct chats close; added again, they open and it can post", func(t *testing.T) {
		f := newBotDirect(t)
		require.NoError(t, f.post())

		f.member(f.bot, false)
		f.onLeft(f.bot)
		assert.Equal(t, closed, f.state(f.withAda))
		assert.Equal(t, closed, f.state(f.withBob))
		assert.Equal(t, open, f.state(f.pair), "not the bot's")
		assert.ElementsMatch(t, []types.IDV7{f.withAda, f.withBob}, f.told())
		require.ErrorIs(t, f.post(), chats.ErrReadOnly)

		f.member(f.bot, true)
		f.onBotAdded()
		assert.Equal(t, open, f.state(f.withAda))
		assert.Equal(t, open, f.state(f.withBob))
		assert.ElementsMatch(t, []types.IDV7{f.withAda, f.withBob}, f.told())
		require.NoError(t, f.post())

		// Handled again, nothing changes.
		f.onBotAdded()
		assert.Empty(t, f.told())

		var channels int
		require.NoError(t, f.db.Write().GetConn().QueryRow(t.Context(), `SELECT COUNT(*) FROM chats_members m
			JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
			WHERE m.workspace = $1 AND m."user" = $2 AND c.kind = 'channel'`, f.ws, f.bot).Scan(&channels))
		assert.Zero(t, channels, "the bot joins no channel")
	})

	t.Run("a removal handled after the addition, or twice, leaves them open", func(t *testing.T) {
		f := newBotDirect(t)
		f.member(f.bot, false)
		f.member(f.bot, true)
		f.onBotAdded()
		f.onLeft(f.bot)
		f.onLeft(f.bot)
		assert.Equal(t, open, f.state(f.withAda))
		assert.Empty(t, f.told())

		// Handled in order, then the removal once more.
		f.member(f.bot, false)
		f.onLeft(f.bot)
		f.member(f.bot, true)
		f.onBotAdded()
		f.onLeft(f.bot)
		assert.Equal(t, open, f.state(f.withAda))
		require.NoError(t, f.post())
	})

	t.Run("an addition handled after the bot was removed again leaves them closed", func(t *testing.T) {
		f := newBotDirect(t)
		f.member(f.bot, false)
		f.onLeft(f.bot)
		f.onBotAdded()
		assert.Equal(t, closed, f.state(f.withAda))
	})

	t.Run("the chat with someone who left meanwhile stays closed until they are back", func(t *testing.T) {
		f := newBotDirect(t)
		f.member(f.bot, false)
		f.onLeft(f.bot)
		f.member(f.bob, false)
		f.onLeft(f.bob)
		f.member(f.bot, true)
		f.onBotAdded()
		assert.Equal(t, open, f.state(f.withAda))
		assert.Equal(t, closed, f.state(f.withBob))

		f.member(f.bob, true)
		require.NoError(t, f.OnWorkspaceMemberChanged(t.Context(), f.ws, f.bob, true))
		assert.Equal(t, open, f.state(f.withBob))
		assert.Equal(t, open, f.state(f.pair))
	})
}
