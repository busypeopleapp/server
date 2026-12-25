package callnodes_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// checked is a node on which checks ran.
type checked struct {
	t  *testing.T
	i  *callnodes.Instance
	tx pgx.Tx
	id types.IDV7
}

// silent makes the node last seen, down and checked some time ago; 0: never.
func (c *checked) silent(seen, down, check time.Duration) {
	c.t.Helper()
	ago := func(d time.Duration) *time.Time {
		if d == 0 {
			return nil
		}
		return new(time.Now().Add(-d))
	}
	exec(c.t, c.tx, `UPDATE calls_nodes SET last_seen_at = $1, down_since = $2, health_checked_at = $3 WHERE id = $4`,
		ago(seen), ago(down), ago(check), c.id)
}

// check runs one, and gives the node after it.
func (c *checked) check() *callnodes.Node {
	c.t.Helper()
	require.NoError(c.t, c.i.CheckNodesOnce(c.t.Context()))
	n, err := c.i.Get(c.t.Context(), c.id)
	require.NoError(c.t, err)
	return n
}

func Test_CheckNodesOnce_SQL(t *testing.T) {
	const lately = 30 * time.Second
	i, m, tx := getSQLInstance(t)
	clearNodes(t, tx)
	w := (&control{t: t, tx: tx}).workspace()
	c := &checked{t: t, i: i, tx: tx, id: placedNode{name: "a", seen: time.Second}.insert(t, tx)}
	never := placedNode{name: "never"}.insert(t, tx)
	call, ended := w.call(c.id), w.call(c.id)
	w.member(call, time.Hour)
	w.end(ended)

	n := c.check()
	assert.Equal(t, callnodes.HealthUp, n.Health)
	assert.Nil(t, n.DownSince)

	c.silent(time.Minute, 0, lately)
	n = c.check()
	assert.Equal(t, callnodes.HealthDown, n.Health)
	require.NotNil(t, n.DownSince)
	assert.WithinDuration(t, time.Now(), *n.DownSince, patience)

	c.silent(5*time.Minute, 4*time.Minute, lately)
	n = c.check()
	assert.Equal(t, callnodes.HealthDown, n.Health)
	assert.WithinDuration(t, time.Now().Add(-4*time.Minute), *n.DownSince, patience, "it does not start again")

	// No check for a while: the API was away, not the node.
	c.silent(10*time.Minute, 9*time.Minute, 8*time.Minute)
	n = c.check()
	assert.Equal(t, callnodes.HealthDown, n.Health)
	assert.WithinDuration(t, time.Now(), *n.DownSince, patience)

	// lost expects the end of the call.
	lost := func() {
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, messages.NewCallNodeLost(w.ws, call), mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
	}
	nodes := testhelpers.WatchMetric(t, "bp_callnodes_nodes_lost_total", "kind", "sfu")
	calls := testhelpers.WatchMetric(t, "bp_callnodes_nodes_calls_ended_total")
	c.silent(6*time.Minute, callnodes.LostAfter+time.Second, lately)
	lost()
	assert.Equal(t, callnodes.HealthLost, c.check().Health)
	nodes(1)
	calls(1)
	_, err := i.Place(t.Context(), tx)
	require.ErrorIs(t, err, callnodes.ErrNoMediaServer)

	// Told again while the call is there, but counted once.
	lost()
	c.check()
	nodes(1)
	calls(1)
	w.end(call)
	c.check()

	c.silent(time.Hour, time.Hour, 50*time.Minute)
	assert.Equal(t, callnodes.HealthLost, c.check().Health, "one already lost stays so when the API was away")

	c.silent(time.Second, 0, lately)
	assert.Equal(t, callnodes.HealthUp, c.check().Health, "back")
	got, err := i.Get(t.Context(), never)
	require.NoError(t, err)
	assert.Equal(t, callnodes.HealthRegistered, got.Health)
}

func Test_CheckNodesOnce_Embedded_SQL(t *testing.T) {
	const lately = 30 * time.Second
	i, _, tx := getSQLInstance(t)
	clearNodes(t, tx)
	standalone := placedNode{name: "a", seen: time.Second}.insert(t, tx)
	c := &checked{t: t, i: i, tx: tx, id: placedNode{name: "embedded", seen: time.Second, embedded: true}.insert(t, tx)}
	placed := func() types.IDV7 {
		t.Helper()
		got, err := i.Place(t.Context(), tx)
		require.NoError(t, err)
		require.NotNil(t, got)
		return *got
	}
	c.check()
	assert.Equal(t, c.id, placed(), "enabled, it takes every call")

	c.silent(time.Minute, time.Second, lately)
	assert.Equal(t, callnodes.HealthDown, c.check().Health)
	assert.Equal(t, standalone, placed(), "no longer enabled")

	c.silent(6*time.Minute, callnodes.LostAfter+time.Second, lately)
	require.NoError(t, i.CheckNodesOnce(t.Context()))
	_, err := i.Get(t.Context(), c.id)
	require.ErrorIs(t, err, callnodes.ErrNoSuchNode, "it leaves the list")
}
