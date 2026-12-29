package chats_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_ReopenStuckDirectChats_SQL(t *testing.T) {
	const migration = "20261229084311_reopen_stuck_direct_chats.sql"
	f := newBotDirect(t)
	conn := f.db.Write().GetConn()
	gone, erased := types.NewIDV7Random(), types.NewIDV7Random()
	for _, id := range []types.IDV7{gone, erased} {
		f.exec(
			`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			id,
			id.String()+"@busy.test",
		)
		f.exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, FALSE)`, id, f.ws)
	}
	withGone, withErased := f.direct(f.bot, gone), f.direct(f.ada, erased)
	f.exec(`UPDATE chats SET state = 'closed', last_seq = 7 WHERE workspace = $1 AND id <> $2`, f.ws, f.pair)
	f.exec(`DELETE FROM chats_members WHERE workspace = $1 AND "user" = $2`, f.ws, erased)
	f.exec(`DELETE FROM users_workspaces WHERE workspace = $1 AND "user" = $2`, f.ws, erased)

	tx, err := conn.Begin(t.Context())
	require.NoError(t, err)
	if !testhelpers.RunMigration(t, tx, migration) {
		t.Skip("the migration is applied: its repair is tested while it is not")
	}
	require.NoError(t, tx.Commit(t.Context()))

	assert.Equal(t, repository.ChatStateOpen, f.state(f.withAda))
	assert.Equal(t, repository.ChatStateOpen, f.state(f.withBob))
	assert.Equal(t, repository.ChatStateClosed, f.state(withGone), "one of the pair left")
	assert.Equal(t, repository.ChatStateClosed, f.state(withErased), "one of the pair was erased")

	var events int
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT COUNT(*) FROM chats_events WHERE workspace = $1`, f.ws).
		Scan(&events))
	assert.Equal(t, 2, events, "only the chats opened again")

	var (
		seq, last int64
		data      []byte
	)
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT e.seq, c.last_seq, e.data FROM chats_events e
		JOIN chats c ON c.workspace = e.workspace AND c.id = e.chat
		WHERE e.workspace = $1 AND e.chat = $2 AND e.type = $3`, f.ws, f.withAda, chats.EventChatUpdated).
		Scan(&seq, &last, &data))
	assert.Equal(t, int64(8), seq)
	assert.Equal(t, seq, last)
	var got struct {
		Members []types.IDV7 `json:"members"`
	}
	require.NoError(t, json.Unmarshal(data, &got))
	assert.ElementsMatch(t, []types.IDV7{f.bot, f.ada}, got.Members)

	// The same data as the server writes when it opens a chat, but the order
	// of the members.
	f.exec(`UPDATE chats SET state = 'closed' WHERE workspace = $1 AND id = $2`, f.ws, f.withAda)
	f.onBotAdded()
	var same bool
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT data - 'members' = $4::JSONB - 'members' FROM chats_events
		WHERE workspace = $1 AND chat = $2 AND seq = $3`, f.ws, f.withAda, seq+1, data).Scan(&same))
	assert.True(t, same)
}
