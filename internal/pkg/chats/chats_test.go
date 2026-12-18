package chats_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_CreateChannel(t *testing.T) {
	ws, admin, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a workspace admin creates it and becomes its admin", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "General"}
		m.workspaces.On("IsMember", mock.Anything, ws, bob).Return(true, nil).Once()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertChat :one").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WithArgs(ws, c.id, repository.ChatMemberRoleAdmin, []types.IDV7{admin}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(admin))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{bob}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(bob))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		expectGet(m, c, admin, repository.ChatMemberRoleAdmin, 2)

		created := testhelpers.WatchMetric(t, "bp_chats_chats_created_total", labelKind, "channel")
		out, err := i.CreateChannel(t.Context(), chats.CreateChannelParams{
			Workspace: ws, Name: "  General ", Visibility: repository.ChatVisibilityPublic,
			Members: []types.IDV7{bob, admin, bob}, Actor: chats.Actor{User: admin, WorkspaceAdmin: true},
		})
		require.NoError(t, err)
		created(1)
		assert.Equal(t, "General", out.Name)
		assert.Equal(t, int64(2), out.MembersCount)
		require.NotNil(t, out.Membership)
		assert.Equal(t, repository.ChatMemberRoleAdmin, out.Membership.Role)
	})

	t.Run("refused to members, without a name, private, or with a stranger", func(t *testing.T) {
		i, m := getInstance(t)
		base := chats.CreateChannelParams{Workspace: ws, Name: "General", Visibility: repository.ChatVisibilityClosed,
			Actor: chats.Actor{User: admin, WorkspaceAdmin: true}}

		p := base
		p.Actor.WorkspaceAdmin = false
		_, err := i.CreateChannel(t.Context(), p)
		require.ErrorIs(t, err, chats.ErrForbidden)

		p = base
		p.Name = "   "
		_, err = i.CreateChannel(t.Context(), p)
		require.ErrorIs(t, err, chats.ErrInvalidName)

		p = base
		p.Visibility = repository.ChatVisibilityPrivate
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(false, nil).Once()
		_, err = i.CreateChannel(t.Context(), p)
		require.ErrorIs(t, err, chats.ErrPrivateUnavailable)

		p = base
		p.Members = []types.IDV7{bob}
		m.workspaces.On("IsMember", mock.Anything, ws, bob).Return(false, nil).Once()
		_, err = i.CreateChannel(t.Context(), p)
		require.ErrorIs(t, err, chats.ErrNotWorkspaceMember)
	})

	t.Run("a used name is ErrNameUsed", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertChat :one").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(errUniqueViolation)
		m.write.ExpectRollback()

		_, err := i.CreateChannel(t.Context(), chats.CreateChannelParams{
			Workspace: ws, Name: "General", Visibility: repository.ChatVisibilityPublic,
			Actor: chats.Actor{User: admin, WorkspaceAdmin: true},
		})
		require.ErrorIs(t, err, chats.ErrNameUsed)
	})
}

func TestInstance_CreateGroup(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	a, b := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("fewer than 3 people is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectPeople(m)
		m.workspaces.On("IsMember", mock.Anything, ws, a).Return(true, nil).Once()
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceGroupMaxMembers).Return(int64(10), nil).Once()
		_, err := i.CreateGroup(
			t.Context(),
			chats.CreateGroupParams{Workspace: ws, Members: []types.IDV7{a}, Actor: chats.Actor{User: me}},
		)
		require.ErrorIs(t, err, chats.ErrGroupSize)
	})

	t.Run("more than the workspace allows is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectPeople(m)
		m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil).Twice()
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceGroupMaxMembers).Return(int64(2), nil).Once()
		_, err := i.CreateGroup(
			t.Context(),
			chats.CreateGroupParams{Workspace: ws, Members: []types.IDV7{a, b}, Actor: chats.Actor{User: me}},
		)
		require.ErrorIs(t, err, chats.ErrGroupSize)
	})
}

func TestInstance_OpenDirect(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	identity := func(m *mocks) {
		m.read.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(
			m.read.NewRows([]string{"user", "signing_key", "version", "created_at", "changed_at"}).
				AddRow(me, make([]byte, 32), int32(1), time.Now(), time.Now()))
	}
	direct := func() testChat {
		return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityPrivate, epoch: new(int64(0))}
	}

	t.Run("creating one needs the workspace switch and an identity", func(t *testing.T) {
		i, m := getInstance(t)
		expectPeople(m)
		m.workspaces.On("IsMember", mock.Anything, ws, other).Return(true, nil)

		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(false, nil).Once()
		_, err := i.OpenDirect(t.Context(), ws, chats.Actor{User: me}, other)
		require.ErrorIs(t, err, chats.ErrPrivateUnavailable)

		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnError(errNoRows)
		_, err = i.OpenDirect(t.Context(), ws, chats.Actor{User: me}, other)
		require.ErrorIs(t, err, chats.ErrNoIdentity)
	})

	t.Run("a new one is private, the other person pending", func(t *testing.T) {
		i, m := getInstance(t)
		expectPeople(m)
		c := direct()
		m.workspaces.On("IsMember", mock.Anything, ws, other).Return(true, nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
		identity(m)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertDirectChat").
			WithArgs(ws, types.NewNullIDV7FromIDV7(&me), pgxmock.AnyArg()).
			WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{me}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		m.write.ExpectQuery("-- name: InsertPendingChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{other}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(other))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		expectDirectMembers(m.read, c, me, other)

		created := testhelpers.WatchMetric(t, "bp_chats_chats_created_total", labelKind, "direct")
		out, err := i.OpenDirect(t.Context(), ws, chats.Actor{User: me}, other)
		require.NoError(t, err)
		created(1)
		assert.Equal(t, repository.ChatVisibilityPrivate, out.Visibility)
		assert.Equal(t, new(int64(0)), out.MLSEpoch)
	})

	t.Run("one with a bot is not encrypted, both members active", func(t *testing.T) {
		i, m := getInstance(t)
		bot := types.NewIDV7Random()
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityClosed, directKey: directKeyOf(me, bot)}
		m.workspaces.On("IsMember", mock.Anything, ws, bot).Return(true, nil).Once()
		expectBot(m, bot)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertBotDirectChat").
			WithArgs(ws, types.NewNullIDV7FromIDV7(&me), directKeyOf(me, bot)).
			WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{me}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{bot}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(bot))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		expectDirectMembers(m.read, c, me, bot)

		// Neither the private chats switch nor an identity is needed.
		out, err := i.OpenDirect(t.Context(), ws, chats.Actor{User: me}, bot)
		require.NoError(t, err)
		assert.Equal(t, repository.ChatVisibilityClosed, out.Visibility)
		assert.Nil(t, out.MLSEpoch)
		assert.Equal(t, new(bot), out.Peer)
	})

	t.Run("one with oneself has a single member, its own peer", func(t *testing.T) {
		i, m := getInstance(t)
		c := direct()
		c.directKey = me.String() + ":" + me.String()
		m.workspaces.On("IsMember", mock.Anything, ws, me).Return(true, nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
		identity(m)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertDirectChat").
			WithArgs(ws, types.NewNullIDV7FromIDV7(&me), me.String()+":"+me.String()).
			WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{me}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 1)
		expectDirectMembers(m.read, c, me)

		out, err := i.OpenDirect(t.Context(), ws, chats.Actor{User: me}, me)
		require.NoError(t, err)
		assert.Equal(t, new(me), out.Peer)
	})

	t.Run("an existing one shows again", func(t *testing.T) {
		i, m := getInstance(t)
		expectPeople(m)
		c := direct()
		m.workspaces.On("IsMember", mock.Anything, ws, other).Return(true, nil).Once()
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
		identity(m)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertDirectChat").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectChatByDirectKey").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: UpdateChatMemberPrefs").
			WithArgs(pgxmock.AnyArg(), pgtype.Bool{}, pgxmock.AnyArg(), pgxmock.AnyArg(), ws, c.id, me).
			WillReturnRows(memberRows(m.write, ws, c.id, me, repository.ChatMemberRoleMember))
		m.write.ExpectCommit()
		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		expectDirectMembers(m.read, c, me, other)

		out, err := i.OpenDirect(t.Context(), ws, chats.Actor{User: me}, other)
		require.NoError(t, err)
		assert.Equal(t, c.id, out.ID)
		require.NotNil(t, out.Peer)
		assert.Equal(t, other, *out.Peer)
	})
}

func TestInstance_Get(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a closed chat is hidden from non-members", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityClosed, name: "secret"}
		expectGet(m, c, me, "", 3)
		_, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrNoSuchChat)
	})

	t.Run("a public channel is visible to everyone, without membership", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		expectGet(m, c, me, "", 3)
		out, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: me})
		require.NoError(t, err)
		assert.Nil(t, out.Membership)
	})
}

func TestInstance_Update(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a channel member cannot rename it", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Update(t.Context(), ws, c.id, chats.UpdateParams{Name: new("x"), Actor: chats.Actor{User: me}})
		require.ErrorIs(t, err, chats.ErrForbidden)
	})

	t.Run("a channel cannot become private", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleAdmin)
		m.write.ExpectRollback()
		_, err := i.Update(t.Context(), ws, c.id, chats.UpdateParams{
			Visibility: new(repository.ChatVisibilityPrivate), Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidVisibility)
	})

	t.Run("an archived chat only accepts being unarchived", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, state: repository.ChatStateArchived, name: "general"}
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleAdmin)
		m.write.ExpectRollback()
		_, err := i.Update(t.Context(), ws, c.id, chats.UpdateParams{Name: new("x"), Actor: chats.Actor{User: me}})
		require.ErrorIs(t, err, chats.ErrReadOnly)
	})

	t.Run("a channel admin renames it", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		renamed := c
		renamed.name = "random"
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleAdmin)
		m.write.ExpectQuery("-- name: UpdateChat :one").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(renamed.rows(m.write))
		expectEvent(m, c, 2, chats.EventChatUpdated)
		expectSystemMessage(m, c, 3, chats.SystemChatRenamed)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		expectGet(m, renamed, me, repository.ChatMemberRoleAdmin, 1)

		out, err := i.Update(
			t.Context(),
			ws,
			c.id,
			chats.UpdateParams{Name: new("random"), Actor: chats.Actor{User: me}},
		)
		require.NoError(t, err)
		assert.Equal(t, "random", out.Name)
	})
}

func TestInstance_Join(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a member cannot join a closed channel", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityClosed, name: "secret"}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(c.ws, c.id).WillReturnRows(c.rows(m.write))
		expectMembership(m.write, c, me, "")
		m.write.ExpectRollback()
		_, err := i.Join(t.Context(), ws, c.id, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrNoSuchChat)
	})

	t.Run("a workspace admin joins a closed channel, recorded in the admin log", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityClosed, name: "secret"}
		m.write.ExpectBegin()
		expectLock(m, c, me, "")
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		expectEvent(m, c, 3, chats.EventMemberJoined)
		expectSystemMessage(m, c, 4, chats.SystemMemberJoined)
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.SubjectType == repository.AdminLogSubjectTypeChat && p.SubjectID == c.id.String() &&
				p.Metadata["action"] == "join"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		expectFlush(m, 2)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 4)

		out, err := i.Join(t.Context(), ws, c.id, chats.Actor{User: me, WorkspaceAdmin: true})
		require.NoError(t, err)
		require.NotNil(t, out.Membership)
	})

	t.Run("a banned user cannot join a public channel", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		m.write.ExpectBegin()
		expectLock(m, c, me, "")
		m.write.ExpectQuery("-- name: IsChatBanned").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(true))
		m.write.ExpectRollback()
		_, err := i.Join(t.Context(), ws, c.id, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrBanned)
	})
}

func TestInstance_Leave(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the last admin of a channel with members cannot leave", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
			visibility: repository.ChatVisibilityPublic, name: "general"}
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleAdmin)
		m.write.ExpectQuery("-- name: CountChatMembers").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"members", "admins"}).AddRow(int64(3), int64(1)))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.Leave(t.Context(), ws, c.id, chats.Actor{User: me}), chats.ErrLastAdmin)
	})

	t.Run("a member leaves, and still gets the event", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{
			ws:         ws,
			id:         types.NewIDV7Random(),
			kind:       repository.ChatKindGroup,
			visibility: repository.ChatVisibilityClosed,
		}
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectExec("-- name: DeleteChatMember").
			WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectQuery("-- name: NextChatSeq").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(5)))
		m.write.ExpectQuery("-- name: InsertChatEvent").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(
				m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
					AddRow(ws, types.NewIDV7Random(), c.id, int64(5), chats.EventMemberLeft, []byte("{}"), []types.IDV7(nil), c.values()[16]),
			)
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
			e, ok := msg.(*messages.ChatEvent)
			return ok && e.EventType == chats.EventMemberLeft && len(e.Also) == 1 && e.Also[0] == me
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		expectSystemMessage(m, c, 6, chats.SystemMemberLeft)
		m.write.ExpectCommit()
		expectFlush(m, 2)

		require.NoError(t, i.Leave(t.Context(), ws, c.id, chats.Actor{User: me}))
	})
}

func TestInstance_DeliverEvent(t *testing.T) {
	ws, chat, a, gone := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)

	var deliver func(context.Context, pgxTx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeChatEvent, mock.Anything).
		Run(func(args mock.Arguments) { deliver, _ = args.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
		Return(nil).
		Maybe()
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.realtime.On("HandleClientFrames", realtime.FrameTyping, mock.Anything).Return().Once()
	m.realtime.On("RemoveClientFrames", realtime.FrameTyping).Return().Maybe()
	m.realtime.On("SetWatchChecker", mock.Anything).Return().Maybe()
	m.realtime.On("Watchers", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.settings.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(12), assert.AnError).Maybe()
	m.write.ExpectBegin().WillReturnError(assert.AnError).Maybe()
	require.NoError(t, i.Start())
	t.Cleanup(i.Stop)

	m.realtime.On("HasWorkspace", ws).Return(true).Once()
	m.read.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(ws, chat).
		WillReturnRows(m.read.NewRows([]string{"user"}).AddRow(a))
	m.realtime.On("SendToUsers", ws, []types.IDV7{a, gone}, mock.MatchedBy(func(f realtime.Frame) bool {
		return f.Type == realtime.FrameChatEvent && *f.Chat == chat && *f.Seq == 7
	})).Return().Once()

	env, err := messages.NewEnvelope(
		broker.ChannelChat.String(),
		messages.NewChatEvent(
			ws,
			chat,
			7,
			chats.EventMemberLeft,
			[]byte(`{}`),
			nil,
			[]types.IDV7{gone},
		),
		types.NullIDV7{},
	)
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))

	// Nothing to do on an instance without sockets for the workspace.
	m.realtime.On("HasWorkspace", ws).Return(false).Once()
	require.NoError(t, deliver(t.Context(), nil, env))
}

func TestInstance_DeliverEventToWatchers(t *testing.T) {
	ws, member, reader, banned := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic, name: "general"}
	i, m := getInstance(t)

	var deliver func(context.Context, pgxTx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeChatEvent, mock.Anything).
		Run(func(args mock.Arguments) { deliver, _ = args.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
		Return(nil).
		Maybe()
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.realtime.On("HandleClientFrames", realtime.FrameTyping, mock.Anything).Return().Once()
	m.realtime.On("RemoveClientFrames", realtime.FrameTyping).Return().Maybe()
	m.realtime.On("SetWatchChecker", mock.Anything).Return().Maybe()
	m.settings.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(12), assert.AnError).Maybe()
	m.write.ExpectBegin().WillReturnError(assert.AnError).Maybe()
	require.NoError(t, i.Start())
	t.Cleanup(i.Stop)

	event := func(eventType string) *messages.Envelope {
		env, err := messages.NewEnvelope(broker.ChannelChat.String(),
			messages.NewChatEvent(ws, c.id, 7, eventType, []byte(`{}`), nil, nil), types.NullIDV7{})
		require.NoError(t, err)
		return env
	}
	expectMembers := func() {
		m.realtime.On("HasWorkspace", ws).Return(true).Once()
		m.read.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(ws, c.id).
			WillReturnRows(m.read.NewRows([]string{"user"}).AddRow(member))
		m.realtime.On("SendToUsers", ws, []types.IDV7{member}, mock.Anything).Return().Once()
	}
	isEvent := mock.MatchedBy(func(f realtime.Frame) bool {
		return f.Type == realtime.FrameChatEvent && *f.Chat == c.id && *f.Seq == 7
	})

	t.Run("readers who are not members get it; members and the banned stop watching", func(t *testing.T) {
		expectMembers()
		m.realtime.On("Watchers", ws, c.id).Return([]types.IDV7{member, reader, banned}).Once()
		m.realtime.On("Unwatch", ws, c.id, []types.IDV7{member}).Return().Once()
		m.read.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).WillReturnRows(c.countRows(m.read, 1))
		expectBanned(m, c, reader, false)
		expectBanned(m, c, banned, true)
		m.realtime.On("Unwatch", ws, c.id, []types.IDV7{banned}).Return().Once()
		m.realtime.On("SendToWatchers", ws, c.id, []types.IDV7{reader}, isEvent).Return().Once()

		require.NoError(t, deliver(t.Context(), nil, event(chats.EventMessageCreated)))
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("a channel no longer public drops its watchers, who get that change", func(t *testing.T) {
		closed := c
		closed.visibility = repository.ChatVisibilityClosed
		expectMembers()
		m.realtime.On("Watchers", ws, c.id).Return([]types.IDV7{reader}).Once()
		m.read.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).WillReturnRows(closed.countRows(m.read, 1))
		m.realtime.On("SendToWatchers", ws, c.id, []types.IDV7{reader}, isEvent).Return().Once()
		m.realtime.On("Unwatch", ws, c.id, []types.IDV7(nil)).Return().Once()

		require.NoError(t, deliver(t.Context(), nil, event(chats.EventChatUpdated)))
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("events for some users only never reach watchers", func(t *testing.T) {
		m.realtime.On("HasWorkspace", ws).Return(true).Once()
		m.realtime.On("SendToUsers", ws, []types.IDV7{member}, mock.Anything).Return().Once()
		env, err := messages.NewEnvelope(broker.ChannelChat.String(),
			messages.NewChatEvent(ws, c.id, 0, chats.EventMemberRead, []byte(`{}`), []types.IDV7{member}, nil),
			types.NullIDV7{})
		require.NoError(t, err)
		// No Watchers expectation left: a call would fail the test.
		require.NoError(t, deliver(t.Context(), nil, env))
	})
}

// directKeyOf is the direct chat key of a pair, sorted.
func directKeyOf(a, b types.IDV7) string {
	if a.String() > b.String() {
		a, b = b, a
	}
	return a.String() + ":" + b.String()
}
