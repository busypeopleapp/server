package chats_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var commitColumns = []string{
	"workspace", "chat", "epoch", "commit", "sender", "sender_device", "created_at", "generation",
}

// expectEventWith expects one change log entry, published with data that
// holds every one of `parts`.
func expectEventWith(m *mocks, c testChat, seq int64, eventType string, parts ...string) {
	m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(c.ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(seq))
	m.write.ExpectQuery("-- name: InsertChatEvent").
		WithArgs(c.ws, c.id, seq, eventType, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(m.write.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients", "created_at"}).
			AddRow(c.ws, types.NewIDV7Random(), c.id, seq, eventType, []byte("{}"), []types.IDV7(nil), time.Now()))
	m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
		e, ok := msg.(*messages.ChatEvent)
		if !ok || e.EventType != eventType {
			return false
		}
		for _, p := range parts {
			if !strings.Contains(string(e.Data), p) {
				return false
			}
		}
		return true
	}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

// expectRestart expects a private chat's MLS group to restart in
// `generation`, `founders` made active, with its event and notice from
// `seq` on.
func expectRestart(m *mocks, c testChat, generation, seq int64, founders ...types.IDV7) {
	m.write.ExpectQuery("-- name: RestartChatMLSGroup").WithArgs(c.ws, c.id).
		WillReturnRows(m.write.NewRows([]string{"mls_generation"}).AddRow(generation))
	if len(founders) > 0 {
		rows := m.write.NewRows([]string{"user"})
		for _, f := range founders {
			rows.AddRow(f)
		}
		m.write.ExpectQuery("-- name: ConfirmChatMembers").WithArgs(c.ws, c.id, founders).WillReturnRows(rows)
	}
	expectEventWith(m, c, seq, chats.EventMLSReset, `"generation":`)
	expectSystemMessage(m, c, seq+1, chats.SystemEncryptionRestarted)
}

func TestInstance_MLSRestart(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	newIdentity := func(m *mocks, c testChat) {
		m.write.ExpectQuery("-- name: SelectUserPrivateChats").WithArgs(me).
			WillReturnRows(m.write.NewRows([]string{"workspace", "id"}).AddRow(c.ws, c.id))
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectExec("-- name: MarkChatMemberPending").WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: DeleteChatMLSUserWelcomes").WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		expectSystemMessage(m, c, 4, chats.SystemSecurityKeyChanged)
	}

	t.Run("a new identity restarts the group of a chat with oneself, the user founding it", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityPrivate, epoch: new(int64(3))}
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		newIdentity(m, c)
		expectMLSMembers(m, c, 1, 0)
		expectRestart(m, c, 1, 5, me)
		expectEventWith(m, c, 7, chats.EventMemberUpdated, me.String())
		m.write.ExpectCommit()
		expectFlush(m, 4)

		restarted := testhelpers.WatchMetric(t, "bp_chats_mls_restarts_total", "reason", "identity_changed")
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEIdentityNew, 2, nil))
		restarted(1)
	})

	t.Run("a new identity restarts a group whose other members are all pending", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 6)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		newIdentity(m, c)
		expectMLSMembers(m, c, 3, 0)
		expectRestart(m, c, 1, 5, me)
		expectEventWith(m, c, 7, chats.EventMemberUpdated, me.String())
		m.write.ExpectCommit()
		expectFlush(m, 4)
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEIdentityNew, 3, nil))
	})

	t.Run("a group with an active member left goes on", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 6)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		newIdentity(m, c)
		expectMLSMembers(m, c, 3, 1)
		expectEventWith(m, c, 5, chats.EventMemberUpdated, me.String())
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.OnIdentityChanged(t.Context(), me, messages.E2EEIdentityNew, 2, nil))
	})

	leave := func(m *mocks, c testChat) {
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectExec("-- name: DeleteChatMember").WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: DeleteChatMLSUserWelcomes").WithArgs(ws, c.id, me).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		expectEvent(m, c, 5, chats.EventMemberLeft)
		expectSystemMessage(m, c, 6, chats.SystemMemberLeft)
	}

	t.Run("the last active member leaving restarts the group, without a founder", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 4)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		leave(m, c)
		expectMLSMembers(m, c, 2, 0)
		expectRestart(m, c, 1, 7)
		m.write.ExpectCommit()
		expectFlush(m, 4)

		restarted := testhelpers.WatchMetric(t, "bp_chats_mls_restarts_total", "reason", "member_left")
		require.NoError(t, i.Leave(t.Context(), ws, c.id, chats.Actor{User: me}))
		restarted(1)
	})

	t.Run("the last member leaving restarts nothing", func(t *testing.T) {
		i, m := getInstance(t)
		c := privateChat(ws, 4)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		leave(m, c)
		expectMLSMembers(m, c, 0, 0)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.Leave(t.Context(), ws, c.id, chats.Actor{User: me}))
	})
}

func TestInstance_MLSGenerations(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	device := types.NewIDV7Random()
	commit := []byte("commit")
	restarted := func(epoch, generation int64) testChat {
		c := privateChat(ws, epoch)
		c.generation = generation
		return c
	}

	t.Run("a commit to a past generation conflicts", func(t *testing.T) {
		i, m := getInstance(t)
		c := restarted(0, 1)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		conflict := testhelpers.WatchMetric(t, "bp_chats_mls_commits_total", "result", "generation_conflict")
		_, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Generation: 0, Epoch: 0, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrGenerationConflict)
		conflict(1)
	})

	t.Run("a message of a past generation conflicts, sent or edited", func(t *testing.T) {
		i, m := getInstance(t)
		c := restarted(2, 1)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: types.NewIDV7Random(), Ciphertext: []byte("x"), Epoch: new(int64(1)), Generation: new(int64(0)),
			Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrGenerationConflict)

		m.write.ExpectBegin()
		expectLock(m, c, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err = i.EditEncrypted(t.Context(), ws, c.id, types.NewIDV7Random(), chats.EncryptedEdit{
			Ciphertext: []byte("x"), Epoch: 1, Generation: new(int64(2)),
		}, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrGenerationConflict)
	})

	t.Run("a ciphertext needs its generation", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: types.NewIDV7Random(), Ciphertext: []byte("x"), Epoch: new(int64(1)), Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrInvalidCiphertext)
		_, err = i.EditEncrypted(t.Context(), ws, types.NewIDV7Random(), types.NewIDV7Random(), chats.EncryptedEdit{
			Ciphertext: []byte("x"), Epoch: 1,
		}, chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrInvalidCiphertext)
	})

	t.Run("commits are listed for the current generation only", func(t *testing.T) {
		i, m := getInstance(t)
		c := restarted(1, 2)
		expectPrivateEnabled(m, ws, true)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		m.read.ExpectQuery("-- name: SelectChatMLSCommits").WithArgs(ws, c.id, int64(2), int64(0), int32(100)).
			WillReturnRows(m.read.NewRows(commitColumns).AddRow(ws, c.id, int64(0), commit,
				types.NewNullIDV7FromIDV7(&me), types.NewNullIDV7FromIDV7(&device), time.Now(), int64(2)))
		list, err := i.Commits(t.Context(), ws, c.id, 0, 100, chats.Actor{User: me})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, int64(2), list[0].Generation)
	})

	t.Run("with nobody active, the first pending member to commit founds the group", func(t *testing.T) {
		i, m := getInstance(t)
		c := restarted(0, 1)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLockPending(m, c, me)
		expectMLSMembers(m, c, 2, 0)
		expectDevice(m.write, device, me, false)
		m.write.ExpectQuery("-- name: AdvanceChatMLSEpoch").WithArgs(ws, c.id, int64(1), int64(0)).
			WillReturnRows(m.write.NewRows([]string{"mls_epoch"}).AddRow(int64(1)))
		m.write.ExpectExec("-- name: InsertChatMLSCommit").
			WithArgs(ws, c.id, int64(1), int64(0), commit, types.NewNullIDV7FromIDV7(&me),
				types.NewNullIDV7FromIDV7(&device)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: ConfirmChatMembers").WithArgs(ws, c.id, []types.IDV7{me}).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(me))
		expectEventWith(m, c, 3, chats.EventMLSCommit, `"generation":1`, me.String())
		m.write.ExpectCommit()
		expectFlush(m, 1)
		epoch, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Generation: 1, Epoch: 0, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.NoError(t, err)
		assert.Equal(t, int64(1), epoch)
	})

	t.Run("with someone active, a pending member does not found the group", func(t *testing.T) {
		i, m := getInstance(t)
		c := restarted(0, 1)
		expectPrivateEnabled(m, ws, true)
		m.write.ExpectBegin()
		expectLockPending(m, c, me)
		expectMLSMembers(m, c, 2, 1)
		m.write.ExpectRollback()
		_, err := i.PostCommit(t.Context(), ws, c.id, chats.CommitParams{
			Device: device, Generation: 1, Epoch: 0, Commit: commit, Actor: chats.Actor{User: me},
		})
		require.ErrorIs(t, err, chats.ErrNotMember)
	})
}

func TestInstance_RestartStuckGroups(t *testing.T) {
	ws := types.NewIDV7Random()
	expectJob := func(m *mocks, locked bool) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("pg_try_advisory_xact_lock").WithArgs("chats.mls_restart_stuck").
			WillReturnRows(m.write.NewRows([]string{"locked"}).AddRow(locked))
	}

	t.Run("a chat with oneself whose only member is pending restarts, nobody made active", func(t *testing.T) {
		i, m := getInstance(t)
		c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityPrivate, epoch: new(int64(2)), generation: 3}
		expectJob(m, true)
		m.write.ExpectQuery("-- name: SelectStuckPrivateChats").WillReturnRows(c.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(c.ws, c.id).WillReturnRows(c.rows(m.write))
		expectMLSMembers(m, c, 1, 0)
		expectRestart(m, c, 4, 1)
		m.write.ExpectCommit()

		restarted := testhelpers.WatchMetric(t, "bp_chats_mls_restarts_total", "reason", "stuck")
		n, err := i.RestartStuckGroups(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		restarted(1)
	})

	t.Run("nothing stuck restarts nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectJob(m, true)
		m.write.ExpectQuery("-- name: SelectStuckPrivateChats").WillReturnRows(m.write.NewRows(chatColumns))
		m.write.ExpectCommit()
		n, err := i.RestartStuckGroups(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("another instance running it is left alone", func(t *testing.T) {
		i, m := getInstance(t)
		expectJob(m, false)
		m.write.ExpectRollback()
		n, err := i.RestartStuckGroups(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
	})
}
