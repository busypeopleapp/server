package chats_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
)

// general is a workspace's default channel.
func general(ws types.IDV7) testChat {
	return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "General", isDefault: true}
}

// expectJoinDefault expects a member put in the workspace's default
// channel, which exists: added when not in it yet.
func expectJoinDefault(m *mocks, ws, user types.IDV7, added bool) {
	c := general(ws)
	m.write.ExpectQuery("-- name: InsertDefaultChannel").WithArgs(ws, "General").WillReturnError(errNoRows)
	m.write.ExpectQuery("-- name: SelectDefaultChannel").WithArgs(ws).WillReturnRows(c.rows(m.write))
	rows := m.write.NewRows([]string{"user"})
	if added {
		rows.AddRow(user)
	}
	m.write.ExpectQuery("-- name: InsertDefaultChannelMembers").WithArgs(ws, types.NewNullIDV7FromIDV7(&user)).
		WillReturnRows(rows)
	if added {
		expectEvent(m, c, 7, chats.EventMemberJoined)
	}
}

func TestInstance_DefaultChannel(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a workspace gets it with every member, who are told", func(t *testing.T) {
		i, m := getInstance(t)
		c := general(ws)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertDefaultChannel").WithArgs(ws, "General").WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertDefaultChannelMembers").WithArgs(ws, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me).AddRow(other))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		got, err := i.EnsureDefaultChannel(t.Context(), ws)
		require.NoError(t, err)
		require.True(t, got.IsDefault)
		require.Equal(t, "General", got.Name)
	})

	t.Run("it is named in the workspace's default language", func(t *testing.T) {
		loc, err := i18n.Get(repository.LocaleFrFR)
		require.NoError(t, err)
		require.NoError(t, loc.Load(t.Context(), nil))
		i, m := getInstance(t)
		m.locale = "fr_FR"
		c := general(ws)
		c.name = "Général"
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertDefaultChannel").WithArgs(ws, "Général").WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertDefaultChannelMembers").WithArgs(ws, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		got, err := i.EnsureDefaultChannel(t.Context(), ws)
		require.NoError(t, err)
		require.Equal(t, "Général", got.Name)
	})

	t.Run("a workspace that has it keeps it", func(t *testing.T) {
		i, m := getInstance(t)
		c := general(ws)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertDefaultChannel").WithArgs(ws, "General").WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectDefaultChannel").WithArgs(ws).WillReturnRows(c.rows(m.write))
		m.write.ExpectCommit()
		got, err := i.EnsureDefaultChannel(t.Context(), ws)
		require.NoError(t, err)
		require.Equal(t, c.id, got.ID)
	})

	t.Run("a member joining the workspace joins it", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectWorkspaceMember(m.write, ws, me, true)
		m.write.ExpectQuery("-- name: ReopenUserDirectChats").
			WithArgs(ws, me).
			WillReturnRows(m.write.NewRows(chatColumns))
		expectJoinDefault(m, ws, me, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, me, true))
	})

	t.Run("it is never left, removed from, banned from, deleted, archived, restricted nor hidden", func(t *testing.T) {
		c := general(ws)
		admin := chats.Actor{User: me, WorkspaceAdmin: true}
		for name, call := range map[string]func(i *chats.Instance) error{
			"leave":  func(i *chats.Instance) error { return i.Leave(t.Context(), ws, c.id, admin) },
			"remove": func(i *chats.Instance) error { return i.RemoveMember(t.Context(), ws, c.id, other, admin) },
			"ban":    func(i *chats.Instance) error { return i.Ban(t.Context(), ws, c.id, other, admin) },
			"delete": func(i *chats.Instance) error { return i.Delete(t.Context(), ws, c.id, admin) },
			"archive": func(i *chats.Instance) error {
				_, err := i.Update(t.Context(), ws, c.id, chats.UpdateParams{Archived: new(true), Actor: admin})
				return err
			},
			"close": func(i *chats.Instance) error {
				closed := repository.ChatVisibilityClosed
				_, err := i.Update(t.Context(), ws, c.id, chats.UpdateParams{Visibility: &closed, Actor: admin})
				return err
			},
		} {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			expectLock(m, c, me, repository.ChatMemberRoleMember)
			m.write.ExpectRollback()
			require.ErrorIs(t, call(i), chats.ErrDefaultChannel, name)
		}

		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).WillReturnRows(c.countRows(m.write, 2))
		m.write.ExpectRollback()
		_, err := i.UpdatePrefs(t.Context(), ws, c.id, chats.Actor{User: me}, chats.PrefsParams{Hidden: new(true)})
		require.ErrorIs(t, err, chats.ErrDefaultChannel, "hide")
	})
}

// countMembers expects the count of a chat's members.
func countMembers(m *mocks, c testChat, n int64) {
	m.write.ExpectQuery("-- name: CountChatMembers").WithArgs(c.ws, c.id).
		WillReturnRows(pgxmock.NewRows([]string{"members", "admins"}).AddRow(n, int64(0)))
}

func TestInstance_DefaultChannelMentions(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	// send posts "@channel" in General: `count` is the members counted (0:
	// not counted), `flag` the @channel kept.
	send := func(t *testing.T, actor chats.Actor, count int64, flag bool) {
		t.Helper()
		i, m := getInstance(t)
		c := general(ws)
		id := types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		if count > 0 {
			countMembers(m, c, count)
		}
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").
			WithArgs(ws, id, c.id, int64(3), types.NewNullIDV7FromIDV7(&me), repository.ChatMessageKindText,
				pgxmock.AnyArg(),
				[]types.IDV7{}, flag, false, pgxmock.AnyArg(), types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, author: &me, body: "@channel"}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(3), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(3)))
		expectMessageEvent(m, c, 3, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{ID: id, Body: "@channel", Actor: actor})
		require.NoError(t, err)
	}

	t.Run("past 1000 members, a member's @channel notifies no one", func(t *testing.T) {
		send(t, chats.Actor{User: me}, chats.MaxOpenDefaultMentions+1, false)
	})
	t.Run("up to 1000 members, anyone's does", func(t *testing.T) {
		send(t, chats.Actor{User: me}, chats.MaxOpenDefaultMentions, true)
	})
	t.Run("a workspace admin's always does", func(t *testing.T) {
		send(t, chats.Actor{User: me, WorkspaceAdmin: true}, 0, true)
	})
}
