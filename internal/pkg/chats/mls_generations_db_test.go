package chats_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_MLSGenerations_SQL(t *testing.T) {
	const migration = "20261202180000_add_chats_mls_generations.sql"
	tx := testhelpers.RealDBTx(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err, sql)
	}
	ws := types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'MLS', $2)`, ws, ws.String())
	user := func() types.IDV7 {
		id := types.NewIDV7Random()
		exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			id, id.String()+"@mls.test")
		return id
	}
	alice, bob := user(), user()
	chat := types.NewIDV7Random()
	exec(`INSERT INTO chats (id, workspace, kind, visibility, name, mls_epoch, last_seq)
		VALUES ($1, $2, 'group', 'private', 'MLS', 3, 1)`, chat, ws)
	exec(
		`INSERT INTO chats_members (workspace, chat, "user", mls_pending) VALUES ($1, $2, $3, FALSE), ($1, $2, $4, TRUE)`,
		ws,
		chat,
		alice,
		bob,
	)
	var applied bool
	require.NoError(t, tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_name = 'chats_messages' AND column_name = 'mls_generation')`).Scan(&applied))
	old := types.NewIDV7Random()
	if applied {
		exec(`INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, ciphertext, epoch, mls_generation)
			VALUES ($1, $2, $3, 1, $4, 'encrypted', '\x01', 2, 0)`, ws, old, chat, alice)
	} else {
		exec(`INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, ciphertext, epoch)
			VALUES ($1, $2, $3, 1, $4, 'encrypted', '\x01', 2)`, ws, old, chat, alice)
	}

	backfilled := testhelpers.RunMigration(t, tx, migration)
	q := repository.New(tx)

	t.Run("existing encrypted messages are of generation 0", func(t *testing.T) {
		if !backfilled {
			t.Skip("the migration is applied: its backfill is tested while it is not")
		}
		var generation *int64
		require.NoError(
			t,
			tx.QueryRow(ctx, `SELECT mls_generation FROM chats_messages WHERE workspace = $1 AND id = $2`,
				ws, old).Scan(&generation),
		)
		assert.Equal(t, new(int64(0)), generation)
	})

	t.Run("a commit applies to the chat's generation only", func(t *testing.T) {
		_, err := q.AdvanceChatMLSEpoch(ctx, &repository.AdvanceChatMLSEpochParams{
			Workspace: ws, ID: chat, Generation: 1, Epoch: 3,
		})
		require.True(t, db.IsErrNotFound(err))
		next, err := q.AdvanceChatMLSEpoch(ctx, &repository.AdvanceChatMLSEpochParams{
			Workspace: ws, ID: chat, Generation: 0, Epoch: 3,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(4), next.Int64)
		require.NoError(t, q.InsertChatMLSCommit(ctx, &repository.InsertChatMLSCommitParams{
			Workspace: ws, Chat: chat, Generation: 0, Epoch: 3, MlsCommit: []byte("c"),
		}))
	})

	t.Run("members are counted with the active ones", func(t *testing.T) {
		counts, err := q.CountChatMLSMembers(ctx, &repository.CountChatMLSMembersParams{Workspace: ws, Chat: chat})
		require.NoError(t, err)
		assert.Equal(t, int64(2), counts.Members)
		assert.Equal(t, int64(1), counts.Active)
	})

	t.Run("a restart starts a new generation at epoch 0, without the old commits and welcomes", func(t *testing.T) {
		device := types.NewIDV7Random()
		exec(`INSERT INTO e2ee_devices (id, "user", name, credential, signature, identity_version)
			VALUES ($1, $2, 'laptop', '\x01', '\x01', 1)`, device, bob)
		require.NoError(t, q.InsertChatMLSWelcome(ctx, &repository.InsertChatMLSWelcomeParams{
			Workspace: ws, Chat: chat, Device: device, Generation: 0, Epoch: 4, Welcome: []byte("w"),
		}))

		generation, err := q.RestartChatMLSGroup(ctx, &repository.RestartChatMLSGroupParams{Workspace: ws, ID: chat})
		require.NoError(t, err)
		assert.Equal(t, int64(1), generation)
		c, err := q.SelectChatForUpdate(ctx, &repository.SelectChatForUpdateParams{Workspace: ws, ID: chat})
		require.NoError(t, err)
		assert.Equal(t, int64(1), c.MlsGeneration)
		assert.Equal(t, db.FromInt8(0), c.MlsEpoch)

		commits, err := q.SelectChatMLSCommits(ctx, &repository.SelectChatMLSCommitsParams{
			Workspace: ws, Chat: chat, Generation: 0, FromEpoch: 0, MaxRows: 10,
		})
		require.NoError(t, err)
		assert.Empty(t, commits)
		welcomes, err := q.SelectDeviceMLSWelcomes(ctx, &repository.SelectDeviceMLSWelcomesParams{
			Workspace: ws, Device: device, MaxRows: 10,
		})
		require.NoError(t, err)
		assert.Empty(t, welcomes)
	})

	t.Run("commits are listed per generation", func(t *testing.T) {
		require.NoError(t, q.InsertChatMLSCommit(ctx, &repository.InsertChatMLSCommitParams{
			Workspace: ws, Chat: chat, Generation: 1, Epoch: 0, MlsCommit: []byte("c1"),
		}))
		commits, err := q.SelectChatMLSCommits(ctx, &repository.SelectChatMLSCommitsParams{
			Workspace: ws, Chat: chat, Generation: 1, FromEpoch: 0, MaxRows: 10,
		})
		require.NoError(t, err)
		require.Len(t, commits, 1)
		assert.Equal(t, int64(1), commits[0].Generation)
	})

	t.Run("an encrypted message carries its generation, kept by its versions", func(t *testing.T) {
		id := types.NewIDV7Random()
		row, err := q.InsertEncryptedChatMessage(ctx, &repository.InsertEncryptedChatMessageParams{
			Workspace: ws, ID: id, Chat: chat, Seq: 2, Ciphertext: []byte("m"), Epoch: 0, Generation: 1,
		})
		require.NoError(t, err)
		assert.Equal(t, db.FromInt8(1), row.MlsGeneration)
		require.NoError(t, q.InsertEncryptedChatMessageEdit(ctx, &repository.InsertEncryptedChatMessageEditParams{
			Workspace: ws, Message: id, Ciphertext: row.Ciphertext, Epoch: row.Epoch, Generation: row.MlsGeneration,
		}))
		edits, err := q.SelectChatMessageEdits(
			ctx,
			&repository.SelectChatMessageEditsParams{Workspace: ws, Message: id},
		)
		require.NoError(t, err)
		require.Len(t, edits, 1)
		assert.Equal(t, db.FromInt8(1), edits[0].MlsGeneration)

		// A generation goes with an epoch, never alone.
		_, err = tx.Exec(ctx, `SAVEPOINT alone`)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `UPDATE chats_messages SET epoch = NULL WHERE workspace = $1 AND id = $2`, ws, id)
		require.Error(t, err)
		_, err = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT alone`)
		require.NoError(t, err)
	})
	t.Run("stuck chats are those with members, none active, past epoch 0", func(t *testing.T) {
		self, fresh, alive := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		exec(`INSERT INTO chats (id, workspace, kind, visibility, direct_key, mls_epoch)
			VALUES ($1, $2, 'direct', 'private', $3, 2)`, self, ws, alice.String()+":"+alice.String())
		exec(`INSERT INTO chats (id, workspace, kind, visibility, name, mls_epoch) VALUES
			($1, $3, 'group', 'private', NULL, 0), ($2, $3, 'group', 'private', NULL, 5)`, fresh, alive, ws)
		exec(`INSERT INTO chats_members (workspace, chat, "user", mls_pending) VALUES
			($1, $2, $5, TRUE), ($1, $3, $5, TRUE), ($1, $4, $5, TRUE), ($1, $4, $6, FALSE)`,
			ws, self, fresh, alive, alice, bob)
		rows, err := q.SelectStuckPrivateChats(ctx)
		require.NoError(t, err)
		var stuck []types.IDV7
		for _, r := range rows {
			if r.Workspace == ws {
				stuck = append(stuck, r.ID)
			}
		}
		// The chat with oneself only: the fresh group waits for a founder,
		// the other has an active member.
		assert.Equal(t, []types.IDV7{self}, stuck)
	})
}
