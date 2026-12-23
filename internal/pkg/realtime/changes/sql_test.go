package changes_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const migration = "20261223063351_create_realtime_changes.sql"

// stored lists the ids stored for an audience, in order.
func stored(t *testing.T, tx pgx.Tx, audience types.IDV7) []types.IDV7 {
	t.Helper()
	rows, err := tx.Query(t.Context(), "SELECT id FROM realtime_changes WHERE audience = $1 ORDER BY id", audience)
	require.NoError(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[types.IDV7])
	require.NoError(t, err)
	return ids
}

func TestInstance_Changes_SQL(t *testing.T) {
	record := func(t *testing.T, tx pgx.Tx, channel broker.Channel, msg messages.Message) types.IDV7 {
		t.Helper()
		i, _ := getInstance(t)
		env := envelope(t, channel, msg)
		require.NoError(t, i.Record(t.Context(), tx, env))
		return env.ID
	}
	moved := func(t *testing.T, tx pgx.Tx, ws types.IDV7, to string) types.IDV7 {
		t.Helper()
		return record(t, tx, broker.ChannelDocuments,
			messages.NewDocumentEvent(ws, "document.moved", []byte(`{"document":"d","folders":["`+to+`"]}`)))
	}

	t.Run("compaction keeps the last of the changes saying the same, per audience", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration)
		ws, other := types.NewIDV7Random(), types.NewIDV7Random()
		moved(t, tx, ws, "a")
		b := moved(t, tx, ws, "b")
		elsewhere := moved(t, tx, other, "a")
		a := moved(t, tx, ws, "a")
		require.Len(t, stored(t, tx, ws), 3)

		n, err := repository.New(tx).CompactRealtimeChanges(t.Context(), time.Now().Add(-time.Hour))
		require.NoError(t, err)
		assert.EqualValues(t, 1, n)
		assert.Equal(t, []types.IDV7{b, a}, stored(t, tx, ws))
		assert.Equal(t, []types.IDV7{elsewhere}, stored(t, tx, other))
	})

	t.Run("a user told twice in two workspaces keeps both", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration)
		user := types.NewIDV7Random()
		for range 2 {
			record(t, tx, broker.ChannelNotifications,
				messages.NewNotificationCreated(types.NewIDV7Random(), []types.IDV7{user, user}, "task.assigned"))
		}
		_, err := repository.New(tx).CompactRealtimeChanges(t.Context(), time.Now().Add(-time.Hour))
		require.NoError(t, err)
		assert.Len(t, stored(t, tx, user), 2)
	})

	t.Run("a change without data is stored", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration)
		user := types.NewIDV7Random()
		id := record(
			t,
			tx,
			broker.ChannelNormal,
			&messages.SessionStarted{UserID: user, SessionID: types.NewIDV7Random()},
		)
		assert.Equal(t, []types.IDV7{id}, stored(t, tx, user))
	})

	t.Run("a user reads their changes and their current workspaces', in order", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration)
		user, ws, left := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		notify := func(ws, user types.IDV7) types.IDV7 {
			return record(t, tx, broker.ChannelNotifications,
				messages.NewNotificationCreated(ws, []types.IDV7{user}, "task.assigned"))
		}
		first := moved(t, tx, ws, "a")
		private := notify(ws, user)
		notify(ws, types.NewIDV7Random()) // another member's
		moved(t, tx, left, "a")           // a workspace the user left
		notify(left, user)                // told to them when they were in it
		own := record(t, tx, broker.ChannelNormal,
			&messages.SessionStarted{UserID: user, SessionID: types.NewIDV7Random()})

		read := func(after types.IDV7, limit int32, workspaces ...types.IDV7) []types.IDV7 {
			rows, err := repository.New(tx).SelectRealtimeChangesAfter(t.Context(),
				&repository.SelectRealtimeChangesAfterParams{
					Audiences: append(
						[]types.IDV7{user},
						workspaces...),
					Workspaces: workspaces,
					After:      after,
					Max:        limit,
				})
			require.NoError(t, err)
			ids := make([]types.IDV7, 0, len(rows))
			for _, r := range rows {
				ids = append(ids, r.ID)
			}
			return ids
		}
		assert.Equal(t, []types.IDV7{first, private, own}, read(types.IDV7{}, 10, ws))
		assert.Equal(t, []types.IDV7{private}, read(first, 1, ws))
		assert.Equal(t, []types.IDV7{own}, read(types.IDV7{}, 10, []types.IDV7{}...))
	})

	t.Run("an erasure deletes the member's names only", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration)
		ws, user := types.NewIDV7Random(), types.NewIDV7Random()
		record(t, tx, broker.ChannelChat,
			&messages.WorkspaceMemberUpdated{WorkspaceID: ws, UserID: user, FirstName: "Ada"})
		kept := record(t, tx, broker.ChannelChat,
			&messages.WorkspaceMemberUpdated{WorkspaceID: ws, UserID: types.NewIDV7Random(), FirstName: "Joan"})
		erased := record(t, tx, broker.ChannelChat, &messages.WorkspaceMemberErased{WorkspaceID: ws, UserID: user})
		assert.Equal(t, []types.IDV7{kept, erased}, stored(t, tx, ws))
	})

	t.Run("the retention deletes a batch of the old ones", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration)
		ws := types.NewIDV7Random()
		old := moved(t, tx, ws, "a")
		kept := moved(t, tx, ws, "b")
		_, err := tx.Exec(t.Context(),
			"UPDATE realtime_changes SET created_at = NOW() - INTERVAL '30 years' WHERE id = $1", old)
		require.NoError(t, err)
		n, err := repository.New(tx).DeleteExpiredRealtimeChanges(t.Context(),
			&repository.DeleteExpiredRealtimeChangesParams{Before: time.Now().AddDate(-20, 0, 0), Max: 10})
		require.NoError(t, err)
		assert.EqualValues(t, 1, n)
		assert.Equal(t, []types.IDV7{kept}, stored(t, tx, ws))
	})
}
