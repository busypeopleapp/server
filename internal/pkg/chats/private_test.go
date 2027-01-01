package chats_test

import (
	"strings"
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
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var (
	deviceColumns = []string{
		"id", "user", "name", "credential", "signature", "identity_version", "created_at", "revoked_at",
	}
	identityColumns = []string{"user", "signing_key", "version", "created_at", "changed_at"}
)

// privateChat is a private group at an MLS epoch.
func privateChat(ws types.IDV7, epoch int64) testChat {
	return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityPrivate, epoch: new(epoch)}
}

// expectPrivateEnabled expects reads of the private chats switch.
func expectPrivateEnabled(m *mocks, ws types.IDV7, enabled bool) {
	m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(enabled, nil)
}

// expectPeople expects the users joining a private chat read, people, not
// bots.
func expectPeople(m *mocks) {
	m.users.On("Get", mock.Anything, mock.Anything, mock.Anything).Return(
		users.UserFromDB(&repository.User{Kind: repository.UserKindPerson}, nil, nil, nil, nil), nil,
	).Maybe()
}

// expectBot expects a user read, an integration's bot.
func expectBot(m *mocks, id types.IDV7) {
	m.users.On("Get", mock.Anything, id, mock.Anything).Return(
		users.UserFromDB(&repository.User{ID: id, Kind: repository.UserKindBot}, nil, nil, nil, nil), nil,
	).Once()
}

// expectLockPending expects the lock of a chat the actor is a pending
// member of.
func expectLockPending(m *mocks, c testChat, actor types.IDV7) {
	m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(c.ws, c.id).WillReturnRows(c.rows(m.write))
	m.write.ExpectQuery("-- name: SelectChatMember :one").WithArgs(c.ws, c.id, actor).
		WillReturnRows(pendingRows(m.write, c.ws, c.id, actor))
}

// expectMLSMembers expects the count of a private chat's members, and of
// the active ones.
func expectMLSMembers(m *mocks, c testChat, members, active int64) {
	m.write.ExpectQuery("-- name: CountChatMLSMembers").WithArgs(c.ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"members", "active"}).AddRow(members, active))
}

// expectDevice expects the lookup of an e2ee device.
func expectDevice(conn pgxmock.PgxConnIface, id, owner types.IDV7, revoked bool) {
	revokedAt := pgtype.Timestamptz{}
	if revoked {
		revokedAt = db.FromTime(time.Now())
	}
	conn.ExpectQuery("-- name: SelectE2EEDevice :one").WithArgs(id).WillReturnRows(conn.NewRows(deviceColumns).
		AddRow(id, owner, "laptop", []byte("cred"), []byte("sig"), int32(1), time.Now(), revokedAt))
}

func TestInstance_SendEncrypted(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	ciphertext := []byte("opaque")

	t.Run("a ciphertext needs its epoch, and nothing in plaintext", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: types.NewIDV7Random(), Ciphertext: ciphertext, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidCiphertext)

		_, err = i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID:         types.NewIDV7Random(),
			Ciphertext: make([]byte, chats.MaxCiphertextSize+1),
			Epoch:      new(int64(0)),
			Generation: new(int64(0)),
			Actor:      chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidCiphertext)

		_, err = i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID:         types.NewIDV7Random(),
			Ciphertext: ciphertext,
			Epoch:      new(int64(0)),
			Generation: new(int64(0)),
			Body:       "hi",
			Actor:      chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrEncryptedOnly)

		// A voice message's metadata goes inside the ciphertext.
		_, err = i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: types.NewIDV7Random(), Ciphertext: ciphertext, Epoch: new(int64(0)), Generation: new(int64(0)),
			Files: []types.IDV7{types.NewIDV7Random()}, Voice: &chats.Voice{DurationMs: 1000},
			Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrEncryptedOnly)
	})

	t.Run("an encrypted message carries encrypted files only", func(t *testing.T) {
		send := func(t *testing.T, mime string) (chats.Message, error) {
			t.Helper()
			i, m := getInstance(t)
			c := privateChat(ws, 4)
			id, f := types.NewIDV7Random(), types.NewIDV7Random()
			expectPrivateEnabled(m, ws, true)
			expectMaxFiles(m, ws, 10)
			m.write.ExpectBegin()
			expectLock(m, c, me, repository.ChatMemberRoleMember)
			m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
			expectNoQuota(t, m, ws)
			m.write.ExpectQuery("-- name: SelectChatFilesForAttach").WithArgs(pgxmock.AnyArg()).
				WillReturnRows(m.write.NewRows(attachColumns).
					AddRow(attachRow{id: f, ws: ws, chat: c.id, uploader: me, mime: mime, size: 4096}.values()...))
			if mime != chats.EncryptedFileMIME {
				m.write.ExpectRollback()
				return i.Send(t.Context(), ws, c.id, chats.SendParams{
					ID:         id,
					Ciphertext: ciphertext,
					Epoch:      new(int64(3)),
					Generation: new(int64(0)),
					Files:      []types.IDV7{f},
					Actor:      chats.Actor{User: me},
				})
			}
			m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
				WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(7)))
			m.write.ExpectQuery("-- name: InsertEncryptedChatMessage :one").WithArgs(anyArgs(10)...).
				WillReturnRows(testMessage{
					ws:         ws,
					id:         id,
					chat:       c.id,
					seq:        7,
					author:     &me,
					kind:       repository.ChatMessageKindEncrypted,
					ciphertext: ciphertext,
					epoch:      new(int64(3)),
				}.rows(m.write))
			m.write.ExpectExec("-- name: AttachChatFiles").WithArgs(id, ws, c.id, []types.IDV7{f}, me).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			m.write.ExpectExec("-- name: InsertChatMessageFiles").WithArgs(ws, id, []types.IDV7{f}).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(7), ws, c.id, me).
				WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(7)))
			m.write.ExpectQuery("-- name: SelectChatMessagesFiles").WithArgs(ws, []types.IDV7{id}).
				WillReturnRows(m.write.NewRows([]string{"message", "id", "name", "mime_type", "size_bytes", "width", "height"}).
					AddRow(id, f, "blob", chats.EncryptedFileMIME, int64(4096), db.FromInt4PTR[int32](nil),
						db.FromInt4PTR[int32](nil)))
			expectMessageEvent(m, c, 7, chats.EventMessageCreated, false)
			m.write.ExpectCommit()
			expectFlush(m, 1)
			return i.Send(t.Context(), ws, c.id, chats.SendParams{
				ID: id, Ciphertext: ciphertext, Epoch: new(int64(3)), Generation: new(int64(0)), Files: []types.IDV7{f},
				Actor: chats.Actor{User: me},
			})
		}

		_, err := send(t, "image/png")
		require.ErrorIs(t, err, chats.ErrEncryptedOnly)

		msg, err := send(t, chats.EncryptedFileMIME)
		require.NoError(t, err)
		assert.Equal(t, repository.ChatMessageKindEncrypted, msg.Kind)
		require.Len(t, msg.Files, 1)
		assert.Equal(t, chats.EncryptedFileMIME, msg.Files[0].MimeType)
	})

	t.Run("a private chat only registers encrypted files", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 4)
		expectPrivateEnabled(m, ws, true)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		require.ErrorIs(t, i.CheckUpload(t.Context(), ws, c.id, "image/png", chats.Actor{User: me}),
			chats.ErrEncryptedOnly)

		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		require.NoError(t, i.CheckUpload(t.Context(), ws, c.id, "Application/Octet-Stream", chats.Actor{User: me}))
	})

	t.Run("a private chat refuses plaintext", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 0)
		expectMaxLength(m, ws, 4000)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: types.NewIDV7Random(), Body: "hi", Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrEncryptedOnly)
	})

	t.Run("other chats refuse ciphertext", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
			visibility: repository.ChatVisibilityClosed}
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID:         types.NewIDV7Random(),
			Ciphertext: ciphertext,
			Epoch:      new(int64(0)),
			Generation: new(int64(0)),
			Actor:      chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrNotPrivate)
	})

	t.Run("an epoch ahead of the group is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 2)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID:         types.NewIDV7Random(),
			Ciphertext: ciphertext,
			Epoch:      new(int64(3)),
			Generation: new(int64(0)),
			Actor:      chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidEpoch)
	})

	t.Run("a pending member cannot post", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 1)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLockPending(m, c, me)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID:         types.NewIDV7Random(),
			Ciphertext: ciphertext,
			Epoch:      new(int64(1)),
			Generation: new(int64(0)),
			Actor:      chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrNotMember)
	})

	t.Run("turned off by the workspace, private chats are unavailable", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 1)
		expectPrivateEnabled(m, ws, false)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID:         types.NewIDV7Random(),
			Ciphertext: ciphertext,
			Epoch:      new(int64(1)),
			Generation: new(int64(0)),
			Actor:      chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrPrivateUnavailable)

		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		_, err = i.Get(t.Context(), ws, c.id, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrPrivateUnavailable)
	})

	t.Run("turned off by the workspace, lists and sync leave private chats out", func(t *testing.T) {
		i, m := getInstance(t)
		expectPrivateEnabled(m, ws, false)
		m.read.ExpectQuery("-- name: SelectUserChats").
			WithArgs(ws, me, repository.NullChatKind{}, false, false, false).
			WillReturnRows(m.read.NewRows(append(append(append([]string{}, chatColumns...), memberColumns...),
				"members_count", "peer")))
		list, err := i.ListMine(t.Context(), ws, me, chats.ListParams{})
		require.NoError(t, err)
		assert.Empty(t, list)

		m.read.ExpectQuery("-- name: SelectChatsSync").WithArgs(ws, me, false).
			WillReturnRows(m.read.NewRows([]string{"id", "last_seq", "last_read_seq", "unread", "mentions", "threads", "unread_thread", "devices"}))
		entries, err := i.Sync(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	t.Run("a member posts an encrypted message", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 4)
		id := types.NewIDV7Random()
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(7)))
		m.write.ExpectQuery("-- name: InsertEncryptedChatMessage :one").
			WithArgs(ws, id, c.id, int64(7), types.NewNullIDV7FromIDV7(&me), ciphertext, int64(3),
				int64(0), types.NullIDV7{}, types.NullIDV7{}).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 7, author: &me,
				kind: repository.ChatMessageKindEncrypted, ciphertext: ciphertext, epoch: new(int64(3))}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, c.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(7), ws, c.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(7)))
		expectMessageEvent(m, c, 7, chats.EventMessageCreated, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		sent := testhelpers.WatchMetric(
			t,
			"bp_chats_messages_sent_total",
			labelKind,
			"encrypted",
			"chat_kind",
			string(c.kind),
		)
		msg, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID:         id,
			Ciphertext: ciphertext,
			Epoch:      new(int64(3)),
			Generation: new(int64(0)),
			Actor:      chats.Actor{User: me},
		})
		require.NoError(t, err)
		sent(1)
		assert.Equal(t, repository.ChatMessageKindEncrypted, msg.Kind)
		assert.Equal(t, ciphertext, msg.Ciphertext)
		assert.Equal(t, new(int64(3)), msg.Epoch)
		assert.Empty(t, msg.Body)
	})
}

func TestInstance_EditEncrypted(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the author replaces the ciphertext, the old one kept", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 2)
		id := types.NewIDV7Random()
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{
				ws:         ws,
				id:         id,
				chat:       c.id,
				seq:        3,
				author:     &me,
				kind:       repository.ChatMessageKindEncrypted,
				ciphertext: []byte("old"),
				epoch:      new(int64(1)),
			}.rows(m.write))
		m.write.ExpectExec("-- name: InsertEncryptedChatMessageEdit").
			WithArgs(ws, id, []byte("old"), db.FromInt8(1), db.FromInt8(0), types.NewNullIDV7FromIDV7(&me)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: UpdateChatMessageCiphertext").WithArgs([]byte("new"), int64(2), int64(0), ws, id).
			WillReturnRows(testMessage{
				ws:         ws,
				id:         id,
				chat:       c.id,
				seq:        3,
				author:     &me,
				kind:       repository.ChatMessageKindEncrypted,
				ciphertext: []byte("new"),
				epoch:      new(int64(2)),
			}.rows(m.write))
		expectAttachments(m.write, ws)
		expectMessageEvent(m, c, 8, chats.EventMessageUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)

		edited := testhelpers.WatchMetric(t, "bp_chats_messages_edited_total")
		msg, err := i.EditEncrypted(t.Context(), ws, c.id, id, chats.EncryptedEdit{
			Ciphertext: []byte("new"), Epoch: 2, Generation: new(int64(0)),
		}, chats.Actor{User: me})
		require.NoError(t, err)
		edited(1)
		assert.Equal(t, []byte("new"), msg.Ciphertext)
	})

	t.Run("a plaintext message is not edited with ciphertext", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 2)
		id := types.NewIDV7Random()
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessageForUpdate").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, kind: repository.ChatMessageKindSystem}.
				rows(m.write))
		m.write.ExpectRollback()

		_, err := i.EditEncrypted(t.Context(), ws, c.id, id, chats.EncryptedEdit{
			Ciphertext: []byte("new"), Epoch: 2, Generation: new(int64(0)),
		}, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrForbidden)
	})
}

func TestInstance_PrivateRefusals(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("no reactions in private chats", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 1)
		id := types.NewIDV7Random()
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: c.id, seq: 3, kind: repository.ChatMessageKindEncrypted}.
				rows(m.write))
		m.write.ExpectRollback()
		err := i.AddReaction(t.Context(), ws, c.id, id, "👍", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrEncryptedOnly)
	})

	t.Run("creating one needs the workspace switch and an identity", func(t *testing.T) {
		i, m := getInstance(t)
		bob, carol := types.NewIDV7Random(), types.NewIDV7Random()
		expectPeople(m)
		m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil)
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceGroupMaxMembers).Return(int64(50), nil)
		p := chats.CreateGroupParams{Workspace: ws, Members: []types.IDV7{bob, carol},
			Actor: chats.Actor{User: me}}

		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(false, nil).Once()
		_, err := i.CreateGroup(t.Context(), p)
		require.ErrorIs(t, err, chats.ErrPrivateUnavailable)

		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnError(errNoRows)
		_, err = i.CreateGroup(t.Context(), p)
		require.ErrorIs(t, err, chats.ErrNoIdentity)
	})

	t.Run("a bot is never in a private chat", func(t *testing.T) {
		i, m := getInstance(t)
		bob, bot := types.NewIDV7Random(), types.NewIDV7Random()
		m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil)
		m.users.On("Get", mock.Anything, bob, mock.Anything).Return(
			users.UserFromDB(&repository.User{ID: bob, Kind: repository.UserKindPerson}, nil, nil, nil, nil), nil,
		)
		expectBot(m, bot)
		_, err := i.CreateGroup(t.Context(), chats.CreateGroupParams{
			Workspace: ws, Members: []types.IDV7{bob, bot}, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrBotInPrivate)

		expectBot(m, bot)
		_, err = i.OpenDirect(t.Context(), ws, chats.Actor{User: types.NewIDV7Random(), Bot: true}, bot)
		require.ErrorIs(t, err, chats.ErrBotInPrivate)

		expectBot(m, bot)
		expectPrivateEnabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(
			m.read.NewRows(identityColumns).AddRow(me, make([]byte, 32), int32(1), time.Now(), time.Now()))
		_, err = i.CreateChannel(t.Context(), chats.CreateChannelParams{
			Workspace: ws, Name: "Secret", Visibility: repository.ChatVisibilityPrivate, Members: []types.IDV7{bot},
			Actor: chats.Actor{User: me, WorkspaceAdmin: true},
		})
		require.ErrorIs(t, err, chats.ErrBotInPrivate)
	})

	t.Run("a bot never sees a private chat, even one it is in", func(t *testing.T) {
		i, m := getInstance(t)
		bot := types.NewIDV7Random()
		c := privateChat(ws, 1)
		m.write.ExpectBegin()
		expectLock(m, c, bot, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.AddMembers(
			t.Context(),
			ws,
			c.id,
			[]types.IDV7{types.NewIDV7Random()},
			chats.Actor{User: bot, Bot: true},
		)
		require.ErrorIs(t, err, chats.ErrNoSuchChat)
	})

	t.Run("a private group has its other members pending", func(t *testing.T) {
		i, m := getInstance(t)
		bob, carol := types.NewIDV7Random(), types.NewIDV7Random()
		expectPeople(m)
		c := privateChat(ws, 0)
		m.workspaces.On("IsMember", mock.Anything, ws, mock.Anything).Return(true, nil)
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceGroupMaxMembers).Return(int64(50), nil)
		expectPrivateEnabled(m, ws, true)
		m.read.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(
			m.read.NewRows(identityColumns).AddRow(me, make([]byte, 32), int32(1), time.Now(), time.Now()))
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertChat :one").WithArgs(anyArgs(8)...).WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: InsertChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{me}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		m.write.ExpectQuery("-- name: InsertPendingChatMembers").
			WithArgs(ws, c.id, repository.ChatMemberRoleMember, []types.IDV7{bob, carol}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(bob).AddRow(carol))
		expectEvent(m, c, 1, chats.EventChatCreated)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 3)

		got, err := i.CreateGroup(t.Context(), chats.CreateGroupParams{
			Workspace: ws, Members: []types.IDV7{bob, carol}, Actor: chats.Actor{User: me},
		})
		require.NoError(t, err)
		assert.Equal(t, repository.ChatVisibilityPrivate, got.Visibility)
		assert.Equal(t, new(int64(0)), got.MLSEpoch)
	})
}

func TestInstance_PostCommit(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	device, bobDevice := types.NewIDV7Random(), types.NewIDV7Random()
	commit := []byte("commit")

	t.Run("an empty commit or too many welcomes are refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.PostCommit(t.Context(), ws, types.NewIDV7Random(), chats.CommitParams{
			Device: device, Epoch: 0, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMLSMessage)

		_, err = i.PostCommit(t.Context(), ws, types.NewIDV7Random(), chats.CommitParams{
			Device: device, Commit: commit, Welcomes: make([]chats.WelcomeParams, chats.MaxMLSWelcomes+1),
			Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMLSMessage)
	})

	t.Run("only active members of private chats commit", func(t *testing.T) {
		i, m := getInstance(t)
		plain := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
			visibility: repository.ChatVisibilityClosed}
		m.write.ExpectBegin()
		expectLock(m, plain, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.PostCommit(t.Context(), ws, plain.id, chats.CommitParams{
			Device: device, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrNotPrivate)

		// A pending member does not commit to a group past its founding.
		c := privateChat(ws, 1)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLockPending(m, c, me)
		m.write.ExpectRollback()
		_, err = i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrNotMember)
	})

	t.Run("a device of someone else, or revoked, is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 0)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectDevice(m.write, device, bob, false)
		m.write.ExpectRollback()
		_, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMLSDevice)

		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectDevice(m.write, device, me, true)
		m.write.ExpectRollback()
		_, err = i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMLSDevice)
	})

	t.Run("a commit at a past epoch conflicts", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 5)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectDevice(m.write, device, me, false)
		m.write.ExpectQuery("-- name: AdvanceChatMLSEpoch").
			WithArgs(ws, c.id, int64(0), int64(4)).
			WillReturnError(errNoRows)
		m.write.ExpectRollback()
		conflict := testhelpers.WatchMetric(t, "bp_chats_mls_commits_total", "result", "epoch_conflict")
		_, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Epoch: 4, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrEpochConflict)
		conflict(1)
	})

	t.Run("a welcome for a stranger's device is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 2)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectDevice(m.write, device, me, false)
		m.write.ExpectQuery("-- name: AdvanceChatMLSEpoch").WithArgs(ws, c.id, int64(0), int64(2)).
			WillReturnRows(m.write.NewRows([]string{"mls_epoch"}).AddRow(int64(3)))
		m.write.ExpectExec("-- name: InsertChatMLSCommit").WithArgs(anyArgs(7)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectDevice(m.write, bobDevice, bob, false)
		expectMembership(m.write, c, bob, "")
		m.write.ExpectRollback()
		_, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Epoch: 2, Commit: commit, Actor: chats.Actor{User: me},
			Welcomes: []chats.WelcomeParams{{Device: bobDevice, Welcome: []byte("w")}},
		})
		require.ErrorIs(t, err, chats.ErrInvalidMLSDevice)
	})

	t.Run("a commit stores its welcomes and confirms their owners", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 2)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectDevice(m.write, device, me, false)
		m.write.ExpectQuery("-- name: AdvanceChatMLSEpoch").WithArgs(ws, c.id, int64(0), int64(2)).
			WillReturnRows(m.write.NewRows([]string{"mls_epoch"}).AddRow(int64(3)))
		m.write.ExpectExec("-- name: InsertChatMLSCommit").
			WithArgs(ws, c.id, int64(0), int64(2), commit, types.NewNullIDV7FromIDV7(&me),
				types.NewNullIDV7FromIDV7(&device)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectDevice(m.write, bobDevice, bob, false)
		m.write.ExpectQuery("-- name: SelectChatMember :one").WithArgs(ws, c.id, bob).
			WillReturnRows(pendingRows(m.write, ws, c.id, bob))
		m.write.ExpectExec("-- name: InsertChatMLSWelcome").
			WithArgs(ws, c.id, bobDevice, int64(0), int64(3), []byte("w")).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: ConfirmChatMembers").WithArgs(ws, c.id, []types.IDV7{bob}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(bob))
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, c.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(9)))
		m.write.ExpectQuery("-- name: InsertChatEvent").
			WithArgs(ws, c.id, int64(9), chats.EventMLSCommit, pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
				AddRow(ws, types.NewIDV7Random(), c.id, int64(9), chats.EventMLSCommit, []byte("{}"), []types.IDV7(nil), time.Now()),
			)
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
			e, ok := msg.(*messages.ChatEvent)
			return ok && e.EventType == chats.EventMLSCommit && strings.Contains(string(e.Data), bob.String())
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		expectFlush(m, 1)

		accepted := testhelpers.WatchMetric(t, "bp_chats_mls_commits_total", "result", "accepted")
		epoch, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Epoch: 2, Commit: commit, Actor: chats.Actor{User: me},
			Welcomes: []chats.WelcomeParams{{Device: bobDevice, Welcome: []byte("w")}},
		})
		require.NoError(t, err)
		assert.Equal(t, int64(3), epoch)
		accepted(1)
	})
}

func TestInstance_Welcomes(t *testing.T) {
	ws, me, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	device := types.NewIDV7Random()

	t.Run("a device lists its welcomes", func(t *testing.T) {
		i, m := getInstance(t)
		chat, id := types.NewIDV7Random(), types.NewIDV7Random()
		expectDevice(m.read, device, me, false)
		m.read.ExpectQuery("-- name: SelectDeviceMLSWelcomes").WithArgs(ws, device, int32(100)).
			WillReturnRows(m.read.NewRows([]string{"workspace", "id", "chat", "device", "epoch", "welcome", "created_at", "generation"}).
				AddRow(ws, id, chat, device, int64(3), []byte("w"), time.Now(), int64(0)))
		list, err := i.Welcomes(t.Context(), ws, device, 100, chats.Actor{User: me})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, chat, list[0].Chat)
		assert.Equal(t, []byte("w"), list[0].Welcome)
	})

	t.Run("nobody reads another's welcomes", func(t *testing.T) {
		i, m := getInstance(t)
		expectDevice(m.read, device, bob, false)
		_, err := i.Welcomes(t.Context(), ws, device, 100, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrInvalidMLSDevice)
	})

	t.Run("a processed welcome is dropped once", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectDevice(m.write, device, me, false)
		m.write.ExpectExec("-- name: DeleteChatMLSWelcome").WithArgs(ws, id, device).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		require.NoError(t, i.AckWelcome(t.Context(), ws, device, id, chats.Actor{User: me}))

		expectDevice(m.write, device, me, false)
		m.write.ExpectExec("-- name: DeleteChatMLSWelcome").WithArgs(ws, id, device).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		require.ErrorIs(t, i.AckWelcome(t.Context(), ws, device, id, chats.Actor{User: me}), chats.ErrNoSuchWelcome)
	})
}

func TestInstance_OnIdentityChanged(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	privateChats := func(conn pgxmock.PgxConnIface, c testChat) {
		conn.ExpectQuery("-- name: SelectUserPrivateChats").WithArgs(me).
			WillReturnRows(conn.NewRows([]string{"workspace", "id"}).AddRow(c.ws, c.id))
	}

	t.Run("a first identity tells nobody", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectCommit()
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEIdentityNew, 1, nil))
	})

	t.Run("a new identity makes the user pending again, with a notice", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 3)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		privateChats(m.write, c)
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectExec("-- name: MarkChatMemberPending").WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: DeleteChatMLSUserWelcomes").WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		expectSystemMessage(m, c, 4, chats.SystemSecurityKeyChanged)
		expectMLSMembers(m, c, 2, 1)
		expectEvent(m, c, 5, chats.EventMemberUpdated)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEIdentityNew, 2, nil))
	})

	t.Run("a restore is told in private chats", func(t *testing.T) {
		i, m := getInstance(t)
		device := types.NewIDV7Random()
		c := privateChat(ws, 2)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		privateChats(m.write, c)
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectSystemMessage(m, c, 3, chats.SystemAccountRestored)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEAccountRestored, 1, &device))
	})

	t.Run("a revoked device loses its welcomes, direct chats get the notice too", func(t *testing.T) {
		i, m := getInstance(t)
		device := types.NewIDV7Random()
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityPrivate, epoch: new(int64(1))}
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteDeviceMLSWelcomes").WithArgs(device).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		privateChats(m.write, c)
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		expectSystemMessage(m, c, 2, chats.SystemDeviceRemoved)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEDeviceRevoked, 1, &device))
	})
}
