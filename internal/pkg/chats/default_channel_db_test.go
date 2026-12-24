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

func Test_DefaultChannel_SQL(t *testing.T) {
	const migration = "20261201200000_add_chats_default_channel.sql"
	tx := testhelpers.RealDBTx(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err, sql)
	}
	workspace := func() types.IDV7 {
		id := types.NewIDV7Random()
		exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Default', $2)`, id, id.String())
		return id
	}
	member := func(ws types.IDV7, active bool) types.IDV7 {
		id := types.NewIDV7Random()
		exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			id, id.String()+"@default.test")
		exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, $3)`, id, ws, active)
		return id
	}
	channel := func(ws types.IDV7, name, visibility string) types.IDV7 {
		id := types.NewIDV7Random()
		var epoch *int64
		if visibility == "private" {
			epoch = new(int64(0))
		}
		exec(`INSERT INTO chats (id, workspace, kind, visibility, name, mls_epoch, last_seq)
			VALUES ($1, $2, 'channel', $3, $4, $5, 12)`, id, ws, visibility, name, epoch)
		return id
	}

	fresh, adopted, taken := workspace(), workspace(), workspace()
	alice, bob := member(fresh, true), member(fresh, false)
	carol := member(adopted, true)
	general := channel(adopted, "general", "closed")
	exec(
		`INSERT INTO chats_members (workspace, chat, "user", hidden) VALUES ($1, $2, $3, TRUE)`,
		adopted,
		general,
		carol,
	)
	channel(taken, "General", "private")
	if !testhelpers.RunMigration(t, tx, migration) {
		t.Skip("the migration is applied: its backfill is tested while it is not")
	}
	q := repository.New(tx)
	defaultOf := func(ws types.IDV7) *repository.Chat {
		t.Helper()
		c, err := q.SelectDefaultChannel(ctx, ws)
		require.NoError(t, err)
		return c
	}
	members := func(c *repository.Chat) []types.IDV7 {
		t.Helper()
		ids, err := q.SelectChatMemberIDs(
			ctx,
			&repository.SelectChatMemberIDsParams{Workspace: c.Workspace, Chat: c.ID},
		)
		require.NoError(t, err)
		return ids
	}

	t.Run("a workspace without one gets General, its active members in it", func(t *testing.T) {
		c := defaultOf(fresh)
		assert.Equal(t, "General", db.ToString(c.Name))
		assert.Equal(t, repository.ChatVisibilityPublic, c.Visibility)
		assert.Equal(t, []types.IDV7{alice}, members(c), "not the removed member")
		assert.NotContains(t, members(c), bob)
	})

	t.Run("an existing general channel becomes it, public, shown again", func(t *testing.T) {
		c := defaultOf(adopted)
		assert.Equal(t, general, c.ID)
		assert.Equal(t, repository.ChatVisibilityPublic, c.Visibility)
		m, err := q.SelectChatMember(
			ctx,
			&repository.SelectChatMemberParams{Workspace: adopted, Chat: general, UserID: carol},
		)
		require.NoError(t, err)
		assert.False(t, m.Hidden)
	})

	t.Run("beside a private general, it is General (default)", func(t *testing.T) {
		assert.Equal(t, "General (default)", db.ToString(defaultOf(taken).Name))
	})

	t.Run("a new workspace gets it once; a member joins it, read up to now", func(t *testing.T) {
		ws := workspace()
		dave := member(ws, true)
		created, err := q.InsertDefaultChannel(
			ctx,
			&repository.InsertDefaultChannelParams{Workspace: ws, Name: "Général"},
		)
		require.NoError(t, err)
		_, err = q.InsertDefaultChannel(ctx, &repository.InsertDefaultChannelParams{Workspace: ws, Name: "Général"})
		require.ErrorIs(t, err, db.ErrNoRows, "only once")
		added, err := q.InsertDefaultChannelMembers(ctx, &repository.InsertDefaultChannelMembersParams{Workspace: ws})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{dave}, added)
		again, err := q.InsertDefaultChannelMembers(ctx, &repository.InsertDefaultChannelMembersParams{
			Workspace: ws, UserID: types.NewNullIDV7FromIDV7(&dave),
		})
		require.NoError(t, err)
		assert.Empty(t, again, "already in it")
		assert.Equal(t, created.ID, defaultOf(ws).ID)
		assert.Equal(t, "Général", created.Name.String)
	})

	t.Run("a second default channel, or a private one, is refused", func(t *testing.T) {
		_, err := tx.Exec(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `INSERT INTO chats (workspace, kind, visibility, name, is_default)
			VALUES ($1, 'channel', 'public', 'Other', TRUE)`, fresh)
		require.Error(t, err)
		_, err = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	})
}

func Test_InsertDefaultChannel_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := t.Context()
	q := repository.New(tx)
	ws := types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Default', $2)`, ws, ws.String())
	require.NoError(t, err)

	created, err := q.InsertDefaultChannel(ctx, &repository.InsertDefaultChannelParams{Workspace: ws, Name: "Général"})
	require.NoError(t, err)
	assert.Equal(t, "Général", db.ToString(created.Name), "the name given")

	_, err = q.InsertDefaultChannel(ctx, &repository.InsertDefaultChannelParams{Workspace: ws, Name: "General"})
	require.ErrorIs(t, err, db.ErrNoRows, "only once")
	kept, err := q.SelectDefaultChannel(ctx, ws)
	require.NoError(t, err)
	assert.Equal(t, created.ID, kept.ID)
	assert.Equal(t, "Général", db.ToString(kept.Name), "keeps its name")
}
