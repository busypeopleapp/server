package callnodes_test

import (
	"crypto/ed25519"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// exec runs a statement of a test.
func exec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	_, err := tx.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

// clearNodes empties the tables of the nodes, whatever the database holds.
func clearNodes(t *testing.T, tx pgx.Tx) {
	t.Helper()
	exec(t, tx, `DELETE FROM calls_nodes`)
	exec(t, tx, `DELETE FROM calls_keys`)
}

// anyLog accepts every admin log entry.
func anyLog(m *mocks) {
	m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(&adminlogs.AdminLog{}, nil).
		Maybe()
}

func Test_Nodes_SQL(t *testing.T) {
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	m.expectTURNSecret("")
	ctx := t.Context()

	sfu, key, err := i.Create(ctx, callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: " calls-1 ", URL: "wss://sfu.example.test/", Capacity: 100,
	})
	require.NoError(t, err)
	assert.Regexp(t, `^bpn_[A-Za-z0-9_-]{43}$`, key)
	assert.Equal(t, "calls-1", sfu.Name)
	assert.Equal(t, callnodes.HealthRegistered, sfu.Health)
	assert.Equal(t, repository.CallNodeStateActive, sfu.State)
	assert.Equal(t, new(int64(0)), sfu.Calls)
	assert.False(t, sfu.FromInit)

	turn, _, err := i.Create(ctx, callnodes.CreateParams{
		Kind: repository.CallNodeKindTurn, Name: "a-turn", TURNURLs: []string{"turn:turn.example.test"}, Capacity: 200,
		Region: "eu", State: repository.CallNodeStateDraining,
	})
	require.NoError(t, err)
	assert.Equal(t, repository.CallNodeStateDraining, turn.State)

	t.Run("lists, filters and orders", func(t *testing.T) {
		list := func(p callnodes.ListParams) ([]string, int64) {
			p.Limit = 10
			nodes, total, errList := i.List(ctx, p)
			require.NoError(t, errList)
			names := make([]string, len(nodes))
			for j, n := range nodes {
				names[j] = n.Name
			}
			return names, total
		}
		names, total := list(callnodes.ListParams{})
		assert.Equal(t, []string{"calls-1", "a-turn"}, names)
		assert.Equal(t, int64(2), total)
		names, _ = list(callnodes.ListParams{Desc: true})
		assert.Equal(t, []string{"a-turn", "calls-1"}, names)
		names, _ = list(callnodes.ListParams{OrderByName: true})
		assert.Equal(t, []string{"a-turn", "calls-1"}, names)
		names, _ = list(callnodes.ListParams{OrderByName: true, Desc: true})
		assert.Equal(t, []string{"calls-1", "a-turn"}, names)
		names, _ = list(callnodes.ListParams{Kind: new(repository.CallNodeKindTurn)})
		assert.Equal(t, []string{"a-turn"}, names)
		names, _ = list(callnodes.ListParams{Name: new("CALLS")})
		assert.Equal(t, []string{"calls-1"}, names)
	})

	t.Run("a change of state moves its date, another change does not", func(t *testing.T) {
		exec(t, tx, `UPDATE calls_nodes SET state_changed_at = NOW() - INTERVAL '1 day'`)
		got, errUpdate := i.Update(ctx, turn.ID, callnodes.UpdateParams{Region: new("")})
		require.NoError(t, errUpdate)
		assert.Nil(t, got.Region)
		assert.Greater(t, time.Since(got.StateChangedAt), 23*time.Hour)
		got, errUpdate = i.Update(ctx, turn.ID, callnodes.UpdateParams{State: new(repository.CallNodeStateActive)})
		require.NoError(t, errUpdate)
		assert.Less(t, time.Since(got.StateChangedAt), time.Hour)
	})

	t.Run("a new key waits for its first use, unless the old one is dropped", func(t *testing.T) {
		hashes := func() ([]byte, []byte) {
			var current, next []byte
			require.NoError(
				t,
				tx.QueryRow(ctx, `SELECT key_hash, next_key_hash FROM calls_nodes WHERE id = $1`, sfu.ID).
					Scan(&current, &next),
			)
			return current, next
		}
		got, second, errKey := i.ReplaceKey(ctx, sfu.ID, false, nil)
		require.NoError(t, errKey)
		assert.True(t, got.KeyPending)
		current, next := hashes()
		assert.Equal(t, hash(key), current)
		assert.Equal(t, hash(second), next)

		got, third, errKey := i.ReplaceKey(ctx, sfu.ID, true, nil)
		require.NoError(t, errKey)
		assert.False(t, got.KeyPending)
		current, next = hashes()
		assert.Equal(t, hash(third), current)
		assert.Nil(t, next)
	})

	t.Run("counts the ongoing calls and their devices, guests included", func(t *testing.T) {
		seedCalls(t, tx, sfu.ID)
		got, errGet := i.Get(ctx, sfu.ID)
		require.NoError(t, errGet)
		assert.Equal(t, new(int64(2)), got.Calls)
		assert.Equal(t, new(int64(3)), got.Devices)
		assert.True(t, got.InUse)

		var inUse callnodes.InUseError
		require.ErrorAs(t, i.Delete(ctx, sfu.ID, false, nil), &inUse)
		assert.Equal(t, new(int64(2)), inUse.Calls)
	})

	t.Run("a deleted node leaves its calls without node, and ends those going on", func(t *testing.T) {
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.IsType(&messages.CallNodeLost{}), mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Twice()
		require.NoError(t, i.Delete(ctx, sfu.ID, true, nil))
		var left int
		require.NoError(t, tx.QueryRow(ctx, `SELECT COUNT(1) FROM chats_calls WHERE node = $1`, sfu.ID).Scan(&left))
		assert.Zero(t, left)
		_, errGet := i.Get(ctx, sfu.ID)
		require.ErrorIs(t, errGet, callnodes.ErrNoSuchNode)
	})

	t.Run("the TURN key rotates after a TURN server", func(t *testing.T) {
		before, errKeys := i.Keys(ctx, repository.CallKeyKindTurn)
		require.NoError(t, errKeys)
		require.NoError(t, i.Delete(ctx, turn.ID, false, nil))
		after, errKeys := i.Keys(ctx, repository.CallKeyKindTurn)
		require.NoError(t, errKeys)
		assert.Len(t, after, len(before)+1)
	})
}

// seedCalls puts two ongoing calls on a node, with two members' devices and
// a guest's, and what does not count: a device that left, an ended call.
func seedCalls(t *testing.T, tx pgx.Tx, node types.IDV7) {
	t.Helper()
	ws, user, guest := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	// Only the calls matter here: not the workspace, users and guests they
	// refer to.
	exec(t, tx, `SET LOCAL session_replication_role = replica`)
	first, second, ended := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	for _, id := range []types.IDV7{first, second} {
		exec(t, tx, `INSERT INTO chats_calls (workspace, id, kind, node) VALUES ($1, $2, 'audio', $3)`, ws, id, node)
	}
	exec(t, tx, `INSERT INTO chats_calls (workspace, id, kind, node, ended_at, end_reason)
		VALUES ($1, $2, 'audio', $3, NOW(), 'empty')`, ws, ended, node)
	member := `INSERT INTO chats_calls_participants (workspace, "call", "user", device, left_at) VALUES ($1, $2, $3, $4, $5)`
	exec(t, tx, member, ws, first, user, "web", nil)
	exec(t, tx, member, ws, first, user, "phone", nil)
	exec(t, tx, member, ws, first, user, "gone", time.Now())
	exec(t, tx, member, ws, ended, user, "web", nil)
	exec(
		t,
		tx,
		`INSERT INTO chats_calls_guests (workspace, "call", guest, name, device) VALUES ($1, $2, $3, 'Ada', 'web')`,
		ws,
		second,
		guest,
	)
	exec(t, tx, `SET LOCAL session_replication_role = origin`)
}

func Test_EmbeddedTakesTheCalls_SQL(t *testing.T) {
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	ctx := t.Context()
	standalone, _, err := i.Create(ctx, callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: "embedded", URL: "wss://sfu.example.test/", Capacity: 100,
	})
	require.NoError(t, err)
	exec(t, tx, `UPDATE calls_nodes SET last_seen_at = CLOCK_TIMESTAMP()`)
	embedded := types.NewIDV7Random()
	// The name of a standalone node does not stop the embedded one.
	exec(t, tx, `INSERT INTO calls_nodes (id, kind, name, embedded, url, capacity, last_seen_at)
		VALUES ($1, 'sfu', 'embedded', TRUE, 'wss://api.example.test/sfu', 100, CLOCK_TIMESTAMP())`, embedded)

	accepts := func(id types.IDV7) bool {
		n, errGet := i.Get(ctx, id)
		require.NoError(t, errGet)
		return *n.AcceptsCalls
	}
	assert.True(t, accepts(embedded))
	assert.False(t, accepts(standalone.ID))

	exec(t, tx, `UPDATE calls_nodes SET last_seen_at = NOW() - INTERVAL '1 hour' WHERE embedded`)
	assert.False(t, accepts(embedded))
	assert.True(t, accepts(standalone.ID))
}

func Test_Seed_SQL(t *testing.T) {
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	ctx := t.Context()
	key := func(c string) string { return "bpn_" + strings.Repeat(c, 43) }
	sfu := callnodes.InitNode{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100, Key: key("a"),
	}
	turn := callnodes.InitNode{
		Kind: repository.CallNodeKindTurn, Name: "turn-1", TURNURLs: []string{"turn:turn.example.test"}, Capacity: 200,
		Key: key("b"),
	}
	fromInit := func() map[string]bool {
		nodes, _, err := i.List(ctx, callnodes.ListParams{Limit: 10})
		require.NoError(t, err)
		marks := map[string]bool{}
		for _, n := range nodes {
			marks[n.Name] = n.FromInit
		}
		return marks
	}

	created, err := i.Seed(ctx, []callnodes.InitNode{sfu, turn})
	require.NoError(t, err)
	assert.Equal(t, 2, created)
	assert.Equal(t, map[string]bool{"calls-1": true, "turn-1": true}, fromInit())

	// Renamed, and its key replaced: neither creates the node twice.
	nodes, _, err := i.List(ctx, callnodes.ListParams{Limit: 10})
	require.NoError(t, err)
	_, err = i.Update(ctx, nodes[0].ID, callnodes.UpdateParams{Name: new("renamed")})
	require.NoError(t, err)
	_, _, err = i.ReplaceKey(ctx, nodes[1].ID, true, nil)
	require.NoError(t, err)
	created, err = i.Seed(ctx, []callnodes.InitNode{sfu, turn})
	require.NoError(t, err)
	assert.Zero(t, created)
	assert.Equal(t, map[string]bool{"renamed": true, "turn-1": true}, fromInit())

	// No longer listed.
	created, err = i.Seed(ctx, []callnodes.InitNode{turn})
	require.NoError(t, err)
	assert.Zero(t, created)
	assert.Equal(t, map[string]bool{"renamed": false, "turn-1": true}, fromInit())
	_, err = i.Seed(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"renamed": false, "turn-1": false}, fromInit())
}

func Test_Keys_SQL(t *testing.T) {
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	m.expectTURNSecret("")
	ctx := t.Context()
	keys := func(kind repository.CallKeyKind) []callnodes.Key {
		k, err := i.Keys(ctx, kind)
		require.NoError(t, err)
		return k
	}

	// The first run creates a key of each kind, the next ones keep them.
	require.NoError(t, i.MaintainKeysOnce(ctx))
	require.NoError(t, i.MaintainKeysOnce(ctx))
	room, turn := keys(repository.CallKeyKindRoom), keys(repository.CallKeyKindTurn)
	require.Len(t, room, 1)
	require.Len(t, turn, 1)
	assert.Regexp(t, `^r[a-z2-7]{8}$`, room[0].ID)
	assert.Regexp(t, `^t[a-z2-7]{8}$`, turn[0].ID)
	assert.Len(t, turn[0].Secret, 43)
	var public []byte
	require.NoError(t, tx.QueryRow(ctx, `SELECT public FROM calls_keys WHERE id = $1`, room[0].ID).Scan(&public))
	assert.Equal(t, room[0].Private.Public(), ed25519.PublicKey(public))

	node, _, err := i.Create(ctx, callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100,
	})
	require.NoError(t, err)
	ack := func(id string) {
		exec(
			t,
			tx,
			`UPDATE calls_nodes SET last_seen_at = CLOCK_TIMESTAMP(), acked_key = $1 WHERE id = $2`,
			id,
			node.ID,
		)
	}

	// A node never connected does not hold the rotation up.
	state, err := i.RotateKey(ctx, repository.CallKeyKindRoom, false, nil)
	require.NoError(t, err)
	assert.False(t, *state.Rotating)
	require.NotNil(t, state.PreviousValidUntil)
	assert.WithinDuration(t, time.Now().Add(time.Hour), *state.PreviousValidUntil, time.Minute)

	// One in service does, until it holds the new key.
	ack(*state.ID)
	state, err = i.RotateKey(ctx, repository.CallKeyKindRoom, false, nil)
	require.NoError(t, err)
	assert.True(t, *state.Rotating)
	assert.Equal(t, []callnodes.NodeRef{{ID: node.ID, Name: "calls-1"}}, state.WaitingNodes)
	assert.Nil(t, state.PreviousValidUntil)
	_, err = i.RotateKey(ctx, repository.CallKeyKindRoom, false, nil)
	require.ErrorIs(t, err, callnodes.ErrKeyRotating)
	require.NoError(t, i.MaintainKeysOnce(ctx))
	assert.Nil(t, keys(repository.CallKeyKindRoom)[1].ValidUntil)
	ack(*state.ID)
	require.NoError(t, i.MaintainKeysOnce(ctx))
	assert.NotNil(t, keys(repository.CallKeyKindRoom)[1].ValidUntil)

	// Dropping the old key removes all of them, even during a rotation.
	_, err = i.RotateKey(ctx, repository.CallKeyKindRoom, false, nil)
	require.NoError(t, err)
	state, err = i.RotateKey(ctx, repository.CallKeyKindRoom, true, nil)
	require.NoError(t, err)
	assert.True(t, *state.Rotating)
	room = keys(repository.CallKeyKindRoom)
	require.Len(t, room, 1)
	assert.Equal(t, *state.ID, room[0].ID)

	// Keys rotate by themselves, and go once they ended: a TURN one stays
	// for the relays opened with it.
	ack(*state.ID)
	exec(t, tx, `UPDATE calls_keys SET created_at = NOW() - INTERVAL '91 days'`)
	require.NoError(t, i.MaintainKeysOnce(ctx))
	assert.Len(t, keys(repository.CallKeyKindTurn), 2)
	require.Len(t, keys(repository.CallKeyKindRoom), 2)
	ack(keys(repository.CallKeyKindRoom)[0].ID)
	require.NoError(t, i.MaintainKeysOnce(ctx))
	exec(t, tx, `UPDATE calls_keys SET valid_until = NOW() - INTERVAL '10 hours' WHERE valid_until IS NOT NULL`)
	require.NoError(t, i.MaintainKeysOnce(ctx))
	assert.Len(t, keys(repository.CallKeyKindRoom), 1)
	assert.Len(t, keys(repository.CallKeyKindTurn), 2)
	exec(t, tx, `UPDATE calls_keys SET valid_until = NOW() - INTERVAL '12 hours' WHERE valid_until IS NOT NULL`)
	require.NoError(t, i.MaintainKeysOnce(ctx))
	assert.Len(t, keys(repository.CallKeyKindTurn), 1)
}
