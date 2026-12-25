package callnodes_test

import (
	"context"
	"crypto/ed25519"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// placedNode is a node calls may be placed on.
type placedNode struct {
	name string
	// seen is how long ago; 0: never connected.
	seen     time.Duration
	down     time.Duration
	draining bool
	embedded bool
	turn     bool
}

func (n placedNode) insert(t *testing.T, tx pgx.Tx) types.IDV7 {
	t.Helper()
	state, kind := "active", "sfu"
	url, turnURLs, keyHash := new("wss://"+n.name+".test"), []string{}, hash(n.name)
	if n.draining {
		state = "draining"
	}
	if n.turn {
		kind, url, turnURLs = "turn", nil, []string{"turn:turn.test"}
	}
	if n.embedded {
		keyHash = nil
	}
	ago := func(d time.Duration) *time.Time {
		if d == 0 {
			return nil
		}
		return new(time.Now().Add(-d))
	}
	var id types.IDV7
	require.NoError(t, tx.QueryRow(t.Context(), `INSERT INTO calls_nodes
		(kind, name, embedded, url, turn_urls, capacity, state, key_hash, last_seen_at, down_since)
		VALUES ($1, $2, $3, $4, $5, 10, $6, $7, $8, $9) RETURNING id`,
		kind, n.name, n.embedded, url, turnURLs, state, keyHash, ago(n.seen), ago(n.down)).Scan(&id))
	return id
}

func Test_Place_SQL(t *testing.T) {
	const seen = 5 * time.Second
	for name, c := range map[string]struct {
		nodes []placedNode
		want  string
		err   error
	}{
		"no SFU registered: calls without media server": {nodes: []placedNode{{name: "turn", seen: seen, turn: true}}},
		"the first registered of those up": {
			nodes: []placedNode{{name: "a", seen: 10 * time.Second}, {name: "b", seen: time.Second}}, want: "a",
		},
		"an embedded SFU that is up takes every call": {
			nodes: []placedNode{{name: "a", seen: seen}, {name: "e", seen: seen, embedded: true}}, want: "e",
		},
		"an embedded SFU no longer enabled does not": {
			nodes: []placedNode{{name: "a", seen: seen}, {name: "e", seen: time.Minute, embedded: true}}, want: "a",
		},
		"never one draining": {
			nodes: []placedNode{{name: "a", seen: seen, draining: true}, {name: "b", seen: seen}}, want: "b",
		},
		"one up before one down": {
			nodes: []placedNode{{name: "a", seen: time.Minute}, {name: "b", seen: seen}}, want: "b",
		},
		"all down: the one seen last": {
			nodes: []placedNode{{name: "a", seen: 3 * time.Minute}, {name: "b", seen: time.Minute, down: time.Minute}},
			want:  "b",
		},
		"only one draining": {
			nodes: []placedNode{{name: "a", seen: seen, draining: true}}, err: callnodes.ErrNoMediaServer,
		},
		"only one lost": {
			nodes: []placedNode{{name: "a", seen: time.Hour, down: 6 * time.Minute}}, err: callnodes.ErrNoMediaServer,
		},
		"only one that never connected": {
			nodes: []placedNode{{name: "a"}}, err: callnodes.ErrNoMediaServer,
		},
	} {
		t.Run(name, func(t *testing.T) {
			i, _, tx := getSQLInstance(t)
			clearNodes(t, tx)
			names := map[types.IDV7]string{}
			for _, n := range c.nodes {
				names[n.insert(t, tx)] = n.name
			}
			got, err := i.Place(t.Context(), tx)
			require.ErrorIs(t, err, c.err)
			if c.want == "" {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, c.want, names[*got])
		})
	}
}

// Two connections on tables of their own, as a lock is only seen from
// another transaction.
func Test_Place_WhileANodeChanges_SQL(t *testing.T) {
	url := os.Getenv(testhelpers.RealDBEnv)
	if url == "" {
		t.Skipf("%s is not set: real SQL is not tested", testhelpers.RealDBEnv)
	}
	ctx := context.Background()
	schema := pgx.Identifier{"test_" + types.NewIDV7Random().String()}.Sanitize()
	connect := func(t *testing.T) *pgx.Conn {
		conn, err := pgx.Connect(ctx, url)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close(ctx) })
		_, err = conn.Exec(ctx, `SET search_path = `+schema+`, public`)
		require.NoError(t, err)
		return conn
	}
	admin := connect(t)
	run := func(sql string, args ...any) {
		t.Helper()
		_, err := admin.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	run(`CREATE SCHEMA ` + schema)
	t.Cleanup(func() {
		conn := connect(t)
		_, err := conn.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`)
		assert.NoError(t, err)
	})
	run(`CREATE TABLE ` + schema + `.calls_nodes (LIKE public.calls_nodes INCLUDING ALL)`)
	i, _ := getInstance(t)

	for name, change := range map[string]string{
		"drained": `UPDATE calls_nodes SET state = 'draining' WHERE name = 'a'`,
		"deleted": `DELETE FROM calls_nodes WHERE name = 'a'`,
	} {
		t.Run(name, func(t *testing.T) {
			run(`DELETE FROM calls_nodes`)
			for _, n := range []string{"a", "b"} {
				run(`INSERT INTO calls_nodes (kind, name, url, capacity, key_hash, last_seen_at)
					VALUES ('sfu', $1, 'wss://sfu.test', 10, $2, NOW())`, n, hash(n))
			}
			changing, err := admin.Begin(ctx)
			require.NoError(t, err)
			_, err = changing.Exec(ctx, change)
			require.NoError(t, err)

			placing, err := connect(t).Begin(ctx)
			require.NoError(t, err)
			type placed struct {
				node *types.IDV7
				err  error
			}
			done := make(chan placed, 1)
			go func() {
				node, errPlace := i.Place(ctx, placing)
				done <- placed{node, errPlace}
			}()
			select {
			case <-done:
				require.Fail(t, "the node is taken while an admin changes it")
			case <-time.After(200 * time.Millisecond):
			}
			require.NoError(t, changing.Commit(ctx))
			var got placed
			select {
			case got = <-done:
			case <-time.After(patience):
				require.Fail(t, "the call is not placed")
			}
			require.NoError(t, got.err)
			require.NotNil(t, got.node)
			var node string
			require.NoError(
				t,
				placing.QueryRow(ctx, `SELECT name FROM calls_nodes WHERE id = $1`, *got.node).Scan(&node),
			)
			assert.Equal(t, "b", node, "the next one takes the call")

			// And no admin changes the node of a call that is being placed.
			_, err = admin.Exec(ctx, `SET lock_timeout = '100ms'`)
			require.NoError(t, err)
			_, err = admin.Exec(ctx, `UPDATE calls_nodes SET state = 'draining' WHERE id = $1`, *got.node)
			require.ErrorContains(t, err, "lock timeout")
			run(`RESET lock_timeout`)
			require.NoError(t, placing.Commit(ctx))
			run(`UPDATE calls_nodes SET state = 'draining' WHERE id = $1`, *got.node)
		})
	}
}

func Test_Access_SQL(t *testing.T) {
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	m.expectTURNSecret("")
	ctx := t.Context()
	node, _, err := i.Create(ctx, callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100,
	})
	require.NoError(t, err)
	exec(t, tx, `UPDATE calls_nodes SET last_seen_at = CLOCK_TIMESTAMP()`)
	claims := roomtoken.Claims{
		Workspace: types.NewIDV7Random(), Call: types.NewIDV7Random(), User: types.NewIDV7Random(),
		Device: "web", ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}
	_, err = i.Access(ctx, node.ID, claims)
	require.ErrorIs(t, err, callnodes.ErrNoMediaServer, "no key yet")

	require.NoError(t, i.MaintainKeysOnce(ctx))
	// signedBy is the key of the token given for the node.
	signedBy := func() string {
		access, errAccess := i.Access(ctx, node.ID, claims)
		require.NoError(t, errAccess)
		assert.Equal(t, "wss://sfu.example.test/", access.URL)
		keys, errKeys := i.Keys(ctx, repository.CallKeyKindRoom)
		require.NoError(t, errKeys)
		public := map[string]ed25519.PublicKey{}
		for _, k := range keys {
			public[k.ID], _ = k.Private.Public().(ed25519.PublicKey)
		}
		got, errVerify := roomtoken.Verify(public, node.ID, access.Token, time.Now())
		require.NoError(t, errVerify)
		assert.Equal(t, claims.Call, got.Call)
		return got.KeyID
	}
	keys, err := i.Keys(ctx, repository.CallKeyKindRoom)
	require.NoError(t, err)
	old := keys[0].ID
	assert.Equal(t, old, signedBy())
	exec(t, tx, `UPDATE calls_nodes SET acked_key = $1`, old)

	state, err := i.RotateKey(ctx, repository.CallKeyKindRoom, false, nil)
	require.NoError(t, err)
	assert.Equal(t, old, signedBy(), "the SFU does not hold the new key yet")
	exec(t, tx, `UPDATE calls_nodes SET acked_key = $1`, *state.ID)
	assert.Equal(t, *state.ID, signedBy())

	exec(t, tx, `UPDATE calls_nodes SET acked_key = $1`, old)
	_, err = i.RotateKey(ctx, repository.CallKeyKindRoom, true, nil)
	require.NoError(t, err)
	assert.NotEqual(t, old, signedBy(), "a key dropped signs nothing more")

	_, err = i.Access(ctx, types.NewIDV7Random(), claims)
	require.ErrorIs(t, err, callnodes.ErrNoMediaServer, "the SFU was deleted")
}

func Test_TURNServers_Credentials_SQL(t *testing.T) {
	user, expires := types.NewIDV7Random(), time.Now().Add(time.Hour)
	others := []string{"turn:coturn.test"}

	t.Run("the secret of an admin signs, as coturn takes it", func(t *testing.T) {
		i, m, tx := getSQLInstance(t)
		clearNodes(t, tx)
		m.expectTURNSecret("set")
		access, err := i.TURNServers(t.Context(), user, expires, others)
		require.NoError(t, err)
		wantUsername, wantCredential := roomtoken.TURNCredentials("set", "", user, expires)
		assert.Equal(t, callnodes.TURNAccess{URLs: others, Username: wantUsername, Credential: wantCredential}, access)

		access, err = i.TURNServers(t.Context(), user, expires, nil)
		require.NoError(t, err)
		assert.Empty(t, access, "no server at all")
	})

	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	anyLog(m)
	m.expectTURNSecret("")
	ctx := t.Context()
	require.NoError(t, i.MaintainKeysOnce(ctx))
	access, err := i.TURNServers(ctx, user, expires, others)
	require.NoError(t, err)
	assert.Empty(t, access, "no TURN server knows the key")

	node := func(name string) types.IDV7 {
		n, _, errCreate := i.Create(ctx, callnodes.CreateParams{
			Kind: repository.CallNodeKindTurn, Name: name, TURNURLs: []string{"turn:" + name + ".test"}, Capacity: 10,
		})
		require.NoError(t, errCreate)
		return n.ID
	}
	first, second := node("a"), node("b")
	// signedBy is the key that signs, whose secret must be the right one.
	signedBy := func() string {
		got, errSign := i.TURNServers(ctx, user, expires, others)
		require.NoError(t, errSign)
		parsed, errSign := roomtoken.ParseTURNUsername(got.Username)
		require.NoError(t, errSign)
		keys, errSign := i.Keys(ctx, repository.CallKeyKindTurn)
		require.NoError(t, errSign)
		for _, k := range keys {
			if k.ID == parsed.KeyID {
				assert.Equal(t, roomtoken.TURNCredential(k.Secret, got.Username), got.Credential)
			}
		}
		return parsed.KeyID
	}
	ack := func(id types.IDV7, key string) {
		exec(t, tx, `UPDATE calls_nodes SET last_seen_at = CLOCK_TIMESTAMP(), acked_key = $1 WHERE id = $2`, key, id)
	}
	old := signedBy()
	ack(first, old)
	ack(second, old)

	state, err := i.RotateKey(ctx, repository.CallKeyKindTurn, false, nil)
	require.NoError(t, err)
	assert.Equal(t, old, signedBy(), "no TURN server holds the new key")
	ack(first, *state.ID)
	assert.Equal(t, old, signedBy(), "one of them does not")

	// Deleted meanwhile: a third key, that the other does not hold either.
	require.NoError(t, i.Delete(ctx, second, true, nil))
	assert.Equal(t, *state.ID, signedBy(), "the newest that all of them hold")

	state, err = i.RotateKey(ctx, repository.CallKeyKindTurn, true, nil)
	require.NoError(t, err)
	assert.Equal(t, *state.ID, signedBy(), "a key dropped signs nothing more")
}

// The addresses a device gets, by the load of the TURN nodes.
func Test_TURNServers_Choice_SQL(t *testing.T) {
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	m.expectTURNSecret("set")
	const seen = 5 * time.Second
	for _, n := range []struct {
		placedNode

		capacity, relays int
	}{
		{placedNode{name: "half", seen: seen}, 10, 5},
		{placedNode{name: "large", seen: seen}, 1000, 100},
		{placedNode{name: "third", seen: seen}, 9, 3},
		{placedNode{name: "drained", seen: seen, draining: true}, 10, 0},
		{placedNode{name: "down", seen: time.Minute}, 10, 0},
		{placedNode{name: "never"}, 10, 0},
	} {
		n.turn = true
		id := n.insert(t, tx)
		exec(t, tx, `UPDATE calls_nodes SET turn_urls = ARRAY['turn:' || name || '.test', 'turns:' || name || '.test'],
			capacity = $1, status = JSONB_BUILD_OBJECT('load', JSONB_BUILD_OBJECT('at', NOW(), 'relays', $2::INT))
			WHERE id = $3`, n.capacity, n.relays, id)
	}
	given := func() []string {
		t.Helper()
		access, err := i.TURNServers(t.Context(), types.NewIDV7Random(), time.Now().Add(time.Hour),
			[]string{"turn:coturn.test"})
		require.NoError(t, err)
		assert.NotEmpty(t, access.Credential)
		return access.URLs
	}
	both := func(a, b string) []string {
		return []string{"turn:" + a + ".test", "turns:" + a + ".test", "turn:" + b + ".test", "turns:" + b + ".test"}
	}
	assert.Equal(t, both("large", "third"), given(), "the two least loaded, for their size")

	exec(t, tx, `UPDATE calls_nodes SET state = 'draining' WHERE name = 'large'`)
	assert.Equal(t, both("third", "half"), given(), "a drained one is no longer given")

	exec(t, tx, `UPDATE calls_nodes SET last_seen_at = NOW() - INTERVAL '1 minute' WHERE name = 'half'`)
	assert.Equal(t, []string{"turn:third.test", "turns:third.test"}, given(), "a single one left")

	exec(t, tx, `UPDATE calls_nodes SET state = 'draining'`)
	assert.Equal(t, []string{"turn:coturn.test"}, given(), "other servers, without any node")
}

// The calls that nodes have decide where the next ones go.
func Test_Place_Load_SQL(t *testing.T) {
	i, _, tx := getSQLInstance(t)
	clearNodes(t, tx)
	w := (&control{t: t, tx: tx}).workspace()
	const seen = 5 * time.Second
	small := placedNode{name: "small", seen: seen}.insert(t, tx)
	placed := func() types.IDV7 {
		t.Helper()
		got, err := i.Place(t.Context(), tx)
		require.NoError(t, err)
		require.NotNil(t, got)
		return *got
	}
	call := w.call(small)
	w.member(call, time.Hour)
	w.guest(call)
	assert.Equal(t, small, placed(), "the only one")

	// Added during that call.
	large := placedNode{name: "large", seen: seen}.insert(t, tx)
	exec(t, tx, `UPDATE calls_nodes SET capacity = 100 WHERE id = $1`, large)
	assert.Equal(t, large, placed(), "the empty one")
	other := w.call(large)
	for range 3 {
		w.member(other, time.Hour)
	}
	assert.Equal(t, large, placed(), "more devices, for a larger capacity")

	// Drained: those of its calls stay, and people still join them.
	exec(t, tx, `UPDATE calls_nodes SET state = 'draining' WHERE id = $1`, large)
	w.member(other, 0)
	assert.Equal(t, small, placed())
	node, err := i.Get(t.Context(), large)
	require.NoError(t, err)
	assert.True(t, node.InUse)
	assert.Equal(t, new(int64(4)), node.Devices)
	w.end(other)
	node, err = i.Get(t.Context(), large)
	require.NoError(t, err)
	assert.False(t, node.InUse, "it can be stopped")

	for range 9 {
		w.member(call, time.Hour)
	}
	assert.Equal(t, small, placed(), "full, as there is no other")
	exec(t, tx, `UPDATE calls_nodes SET state = 'active' WHERE id = $1`, large)
	assert.Equal(t, large, placed(), "devices of ended calls do not count")
	w.end(call)
	exec(t, tx, `UPDATE chats_calls_participants SET left_at = NOW()`)
	assert.Equal(t, small, placed(), "both empty: the first registered")
}

func Test_Embedded_SQL(t *testing.T) {
	c := newControl(t, "")
	dial := c.Embedded("wss://api.example.test/v1/sfu", 50)
	var first types.IDV7
	for range 2 {
		conn, err := dial(t.Context())
		require.NoError(t, err)
		p := &peer{t: t, conn: conn}
		p.tell(callcontrol.TypeHello, callcontrol.Hello{BootID: types.NewIDV7Random()})
		w, err := callcontrol.Decode[callcontrol.Welcome](p.next(callcontrol.TypeWelcome))
		require.NoError(t, err)
		assert.Equal(t, "wss://api.example.test/v1/sfu", w.Config.URL)
		node, err := c.nodes.Get(t.Context(), w.Config.Node)
		require.NoError(t, err)
		assert.True(t, node.Embedded)
		assert.Equal(t, callnodes.EmbeddedName, node.Name)
		if first.Zero() {
			first = node.ID
		}
		assert.Equal(t, first, node.ID, "it keeps its node")
		placed, err := c.nodes.Place(t.Context(), c.tx)
		require.NoError(t, err)
		assert.Equal(t, &node.ID, placed)
		conn.Close(callcontrol.CloseNormal, "")
		// Serve runs on its own: its transaction is free again once it left.
		time.Sleep(200 * time.Millisecond)
	}
}
