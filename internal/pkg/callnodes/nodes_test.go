package callnodes_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_Get_healthAndUse(t *testing.T) {
	now := time.Now()
	load := func(relays string) []byte {
		return []byte(`{"version": "1.12.0", "public_ips": ["203.0.113.7"], "load": {"at": "2026-12-24T10:00:00Z",` +
			relays + `"bandwidth_out": 4000000, "cpu": 12.5}}`)
	}
	for name, tt := range map[string]struct {
		node    *repository.CallsNode
		change  func(n *repository.CallsNode)
		calls   int64
		health  callnodes.Health
		accepts *bool
		inUse   bool
	}{
		"SFU never connected": {
			node: sfuNode(), change: func(n *repository.CallsNode) { n.LastSeenAt = db.FromTimePTR(nil) },
			health: callnodes.HealthRegistered, accepts: new(false),
		},
		"SFU up": {node: sfuNode(), health: callnodes.HealthUp, accepts: new(true)},
		"SFU up with calls": {
			node: sfuNode(), calls: 1, health: callnodes.HealthUp, accepts: new(true), inUse: true,
		},
		"SFU draining": {
			node: sfuNode(), change: func(n *repository.CallsNode) { n.State = repository.CallNodeStateDraining },
			health: callnodes.HealthUp, accepts: new(false),
		},
		"SFU silent, with calls": {
			node: sfuNode(), change: func(n *repository.CallsNode) {
				n.LastSeenAt = db.FromTime(now.Add(-callnodes.DownAfter))
			},
			calls: 1, health: callnodes.HealthDown, accepts: new(false), inUse: true,
		},
		"SFU down": {
			node: sfuNode(), change: func(n *repository.CallsNode) {
				n.LastSeenAt, n.DownSince = db.FromTime(now.Add(-time.Hour)), db.FromTime(now.Add(-time.Minute))
			},
			health: callnodes.HealthDown, accepts: new(false),
		},
		"SFU lost": {
			node: sfuNode(), change: func(n *repository.CallsNode) {
				n.LastSeenAt, n.DownSince = db.FromTime(now.Add(-time.Hour)), db.FromTime(now.Add(-callnodes.LostAfter))
			},
			health: callnodes.HealthLost, accepts: new(false),
		},
		"TURN without relays": {
			node: turnNode(), change: func(n *repository.CallsNode) { n.Status = load(`"relays": 0,`) },
			health: callnodes.HealthUp,
		},
		"TURN with relays": {
			node: turnNode(), change: func(n *repository.CallsNode) { n.Status = load(`"relays": 3,`) },
			health: callnodes.HealthUp, inUse: true,
		},
		"TURN disconnected with relays": {
			node: turnNode(), change: func(n *repository.CallsNode) {
				n.Status, n.LastSeenAt = load(`"relays": 3,`), db.FromTime(now.Add(-time.Minute))
			},
			health: callnodes.HealthDown,
		},
		"TURN just drained": {
			node: turnNode(), change: func(n *repository.CallsNode) {
				n.State, n.StateChangedAt = repository.CallNodeStateDraining, now.Add(-30*time.Second)
			},
			health: callnodes.HealthUp, inUse: true,
		},
		"TURN drained a minute ago": {
			node: turnNode(), change: func(n *repository.CallsNode) {
				n.State, n.StateChangedAt = repository.CallNodeStateDraining, now.Add(-time.Minute)
			},
			health: callnodes.HealthUp,
		},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			if tt.change != nil {
				tt.change(tt.node)
			}
			m.expectRead(tt.node, tt.calls, 0, 0)

			got, err := i.Get(t.Context(), tt.node.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.health, got.Health)
			assert.Equal(t, tt.accepts, got.AcceptsCalls)
			assert.Equal(t, tt.inUse, got.InUse)
		})
	}
}

func Test_Get_fields(t *testing.T) {
	t.Run("of an SFU: no relays, and null before the first load", func(t *testing.T) {
		i, m := getInstance(t)
		n := sfuNode()
		n.Region, n.NextKeyHash = db.FromString("eu"), hash("next")
		n.KeyConflictAt = db.FromTime(time.Now().Add(-9 * time.Minute))
		m.expectRead(n, 2, 5, 1)

		got, err := i.Get(t.Context(), n.ID)
		require.NoError(t, err)
		assert.Equal(t, new(int64(2)), got.Calls)
		assert.Equal(t, new(int64(6)), got.Devices)
		assert.Equal(t, new("eu"), got.Region)
		assert.Equal(t, new("wss://sfu.example.test/"), got.URL)
		assert.True(t, got.KeyPending)
		assert.NotNil(t, got.KeyConflictAt)
		assert.Nil(t, got.TURNURLs)
		assert.Nil(t, got.Relays)
		assert.Nil(t, got.LoadAt)
		assert.Nil(t, got.BandwidthOut)
		assert.Nil(t, got.CPU)
		assert.Nil(t, got.Version)
		assert.Nil(t, got.PublicIPs)
	})

	t.Run("of a TURN server: no calls, and its load", func(t *testing.T) {
		i, m := getInstance(t)
		n := turnNode()
		n.KeyConflictAt = db.FromTime(time.Now().Add(-10 * time.Minute))
		n.Status = []byte(`{"version": "1.12.0", "public_ips": ["203.0.113.7"],
			"load": {"at": "2026-12-24T10:00:00Z", "relays": 3, "bandwidth_out": 4000000, "cpu": 12.5}}`)
		m.expectRead(n, 0, 0, 0)

		got, err := i.Get(t.Context(), n.ID)
		require.NoError(t, err)
		assert.Nil(t, got.Calls)
		assert.Nil(t, got.Devices)
		assert.Nil(t, got.AcceptsCalls)
		assert.Nil(t, got.URL)
		assert.Nil(t, got.KeyConflictAt)
		assert.Equal(t, n.TurnUrls, got.TURNURLs)
		assert.Equal(t, new(int64(3)), got.Relays)
		assert.Equal(t, new(int64(4_000_000)), got.BandwidthOut)
		assert.InDelta(t, 12.5, *got.CPU, 0)
		assert.Equal(t, new("1.12.0"), got.Version)
		assert.Equal(t, []string{"203.0.113.7"}, got.PublicIPs)
	})

	t.Run("no such node", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: SelectCallNodes :many").WithArgs(anyArgs(7)...).
			WillReturnRows(pgxmock.NewRows(nodeColumns))

		_, err := i.Get(t.Context(), types.NewIDV7Random())
		require.ErrorIs(t, err, callnodes.ErrNoSuchNode)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: SelectCallNodes :many").WithArgs(anyArgs(7)...).
			WillReturnError(pgx.ErrTxClosed)

		_, err := i.Get(t.Context(), types.NewIDV7Random())
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Create_refuses(t *testing.T) {
	sfu := callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100,
	}
	turn := callnodes.CreateParams{
		Kind: repository.CallNodeKindTurn, Name: "turn-1", TURNURLs: []string{"turn:turn.example.test"}, Capacity: 100,
	}
	with := func(p callnodes.CreateParams, change func(p *callnodes.CreateParams)) callnodes.CreateParams {
		change(&p)
		return p
	}
	for name, tt := range map[string]struct {
		params callnodes.CreateParams
		want   []error
	}{
		"everything wrong at once": {
			callnodes.CreateParams{Kind: "other", State: "off", Region: strings.Repeat("é", 65)},
			[]error{
				callnodes.ErrInvalidKind, callnodes.ErrInvalidName, callnodes.ErrInvalidRegion,
				callnodes.ErrInvalidCapacity, callnodes.ErrInvalidState,
			},
		},
		"blank name": {with(sfu, func(p *callnodes.CreateParams) { p.Name = "  " }), []error{callnodes.ErrInvalidName}},
		"long name": {
			with(sfu, func(p *callnodes.CreateParams) { p.Name = strings.Repeat("a", 129) }),
			[]error{callnodes.ErrInvalidName},
		},
		"large capacity": {
			with(sfu, func(p *callnodes.CreateParams) { p.Capacity = 100_001 }), []error{callnodes.ErrInvalidCapacity},
		},
		"SFU without url": {with(sfu, func(p *callnodes.CreateParams) { p.URL = "" }), []error{callnodes.ErrMissingURL}},
		"SFU over https": {
			with(sfu, func(p *callnodes.CreateParams) { p.URL = "https://sfu.example.test/" }),
			[]error{callnodes.ErrInvalidURL},
		},
		"SFU without host": {with(sfu, func(p *callnodes.CreateParams) { p.URL = "wss:///x" }), []error{callnodes.ErrInvalidURL}},
		"SFU with credentials": {
			with(sfu, func(p *callnodes.CreateParams) { p.URL = "wss://a:b@sfu.example.test/" }),
			[]error{callnodes.ErrInvalidURL},
		},
		"SFU with turn_urls": {
			with(sfu, func(p *callnodes.CreateParams) { p.TURNURLs = turn.TURNURLs }),
			[]error{callnodes.ErrTURNURLsNotAllowed},
		},
		"TURN without turn_urls": {
			with(turn, func(p *callnodes.CreateParams) { p.TURNURLs = nil }), []error{callnodes.ErrMissingTURNURLs},
		},
		"TURN with a STUN address": {
			with(turn, func(p *callnodes.CreateParams) { p.TURNURLs = []string{"stun:turn.example.test"} }),
			[]error{callnodes.ErrInvalidTURNURLs},
		},
		"TURN with nine addresses": {
			with(turn, func(p *callnodes.CreateParams) {
				p.TURNURLs = strings.Split(strings.Repeat("turn:turn.example.test ", 9), " ")[:9]
			}),
			[]error{callnodes.ErrInvalidTURNURLs},
		},
		"TURN with url": {
			with(turn, func(p *callnodes.CreateParams) { p.URL = sfu.URL }), []error{callnodes.ErrURLNotAllowed},
		},
	} {
		t.Run(name, func(t *testing.T) {
			i, _ := getInstance(t)
			_, key, err := i.Create(t.Context(), tt.params)
			for _, want := range tt.want {
				require.ErrorIs(t, err, want)
			}
			assert.Empty(t, key)
		})
	}
}

func Test_Create_usedName(t *testing.T) {
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: InsertCallNode :one").WithArgs(anyArgs(9)...).WillReturnError(
		&pgconn.PgError{Code: "23505", ConstraintName: "calls_nodes_name_unique"})
	m.write.ExpectRollback()

	_, _, err := i.Create(t.Context(), callnodes.CreateParams{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100,
	})
	require.ErrorIs(t, err, callnodes.ErrUsedName)
}

func Test_Update(t *testing.T) {
	t.Run("logs what changed", func(t *testing.T) {
		i, m := getInstance(t)
		n := sfuNode()
		m.write.ExpectBegin()
		m.expectLock(n)
		m.write.ExpectExec("-- name: UpdateCallNode :exec").
			WithArgs("calls-1", n.Url, []string{}, db.NullString(""), int32(50), repository.CallNodeStateDraining, n.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.expectLog(repository.AdminLogActionUpdate, repository.AdminLogSubjectTypeCallNode, map[string]string{
			"name":              "calls-1",
			"state":             "draining",
			"previous_state":    "active",
			"capacity":          "50",
			"previous_capacity": "100",
		})
		m.expectRead(n, 0, 0, 0)
		m.write.ExpectCommit()

		_, err := i.Update(t.Context(), n.ID, callnodes.UpdateParams{
			State: new(repository.CallNodeStateDraining), Capacity: new(int32(50)),
		})
		require.NoError(t, err)
	})

	t.Run("writes and logs nothing without change", func(t *testing.T) {
		i, m := getInstance(t)
		n := sfuNode()
		m.write.ExpectBegin()
		m.expectLock(n)
		m.expectRead(n, 0, 0, 0)
		m.write.ExpectCommit()

		_, err := i.Update(t.Context(), n.ID, callnodes.UpdateParams{State: new(repository.CallNodeStateActive)})
		require.NoError(t, err)
	})

	t.Run("refuses the fields of the other kind", func(t *testing.T) {
		i, m := getInstance(t)
		n := sfuNode()
		m.write.ExpectBegin()
		m.expectLock(n)
		m.write.ExpectRollback()

		_, err := i.Update(t.Context(), n.ID, callnodes.UpdateParams{TURNURLs: &[]string{"turn:turn.example.test"}})
		require.ErrorIs(t, err, callnodes.ErrTURNURLsNotAllowed)
	})
}

func Test_embeddedNodeIsReadOnly(t *testing.T) {
	embedded := sfuNode()
	embedded.Embedded, embedded.KeyHash = true, nil
	for name, change := range map[string]func(i *callnodes.Instance) error{
		"update": func(i *callnodes.Instance) error {
			_, err := i.Update(t.Context(), embedded.ID, callnodes.UpdateParams{})
			return err
		},
		"key": func(i *callnodes.Instance) error {
			_, _, err := i.ReplaceKey(t.Context(), embedded.ID, true, nil)
			return err
		},
		"delete": func(i *callnodes.Instance) error { return i.Delete(t.Context(), embedded.ID, true, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			m.expectLock(embedded)
			m.write.ExpectRollback()
			require.ErrorIs(t, change(i), callnodes.ErrEmbedded)
		})
	}
}

func Test_Delete(t *testing.T) {
	t.Run("refuses a node in use", func(t *testing.T) {
		i, m := getInstance(t)
		n := sfuNode()
		m.write.ExpectBegin()
		m.expectLock(n)
		m.expectRead(n, 2, 5, 1)
		m.write.ExpectRollback()

		err := i.Delete(t.Context(), n.ID, false, nil)
		var inUse callnodes.InUseError
		require.ErrorAs(t, err, &inUse)
		assert.Equal(t, callnodes.InUseError{Calls: new(int64(2)), Devices: new(int64(6))}, inUse)
	})

	t.Run("deletes it with force", func(t *testing.T) {
		i, m := getInstance(t)
		n := sfuNode()
		m.write.ExpectBegin()
		m.expectLock(n)
		m.expectRead(n, 2, 5, 1)
		ws, calls := types.NewIDV7Random(), []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
		m.expectCalls(n, ws, calls...)
		for _, call := range calls {
			m.broker.On("Publish", mock.Anything, broker.ChannelNormal, messages.NewCallNodeLost(ws, call), mock.Anything).
				Return(types.NewIDV7Random(), nil).
				Once()
		}
		m.write.ExpectExec("-- name: DeleteCallNode :exec").
			WithArgs(n.ID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.expectLog(repository.AdminLogActionDelete, repository.AdminLogSubjectTypeCallNode,
			map[string]string{"name": "calls-1", "force": "true", "in_use": "true"})
		m.write.ExpectCommit()

		require.NoError(t, i.Delete(t.Context(), n.ID, true, nil))
	})

	t.Run("does not rotate the TURN secret of an admin", func(t *testing.T) {
		i, m := getInstance(t)
		n := turnNode()
		m.expectTURNSecret("set")
		m.write.ExpectBegin()
		m.expectLock(n)
		m.expectRead(n, 0, 0, 0)
		m.expectCalls(n, types.IDV7{})
		m.write.ExpectExec("-- name: DeleteCallNode :exec").
			WithArgs(n.ID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.expectLog(repository.AdminLogActionDelete, repository.AdminLogSubjectTypeCallNode, nil)
		m.write.ExpectCommit()

		require.NoError(t, i.Delete(t.Context(), n.ID, false, nil))
	})

	t.Run("no such node", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectCallNodeForUpdate :one").WithArgs(anyArgs(1)...).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		require.ErrorIs(t, i.Delete(t.Context(), types.NewIDV7Random(), false, nil), callnodes.ErrNoSuchNode)
	})
}

func Test_Seed_refuses(t *testing.T) {
	key := "bpn_" + strings.Repeat("a", 43)
	valid := callnodes.InitNode{
		Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100, Key: key,
	}
	other := valid
	other.Name = "calls-2"
	sameName := valid
	sameName.Key = "bpn_" + strings.Repeat("b", 43)
	short, noCapacity := valid, valid
	short.Key = "bpn_" + strings.Repeat("a", 42)
	noCapacity.Capacity = 0

	for name, tt := range map[string]struct {
		nodes []callnodes.InitNode
		want  error
	}{
		"a short key":   {[]callnodes.InitNode{short}, callnodes.ErrInvalidNodeKey},
		"no capacity":   {[]callnodes.InitNode{noCapacity}, callnodes.ErrInvalidCapacity},
		"the same key":  {[]callnodes.InitNode{valid, other}, callnodes.ErrDuplicateNode},
		"the same name": {[]callnodes.InitNode{valid, sameName}, callnodes.ErrDuplicateNode},
	} {
		t.Run(name, func(t *testing.T) {
			i, _ := getInstance(t)
			_, err := i.Seed(t.Context(), tt.nodes)
			require.ErrorIs(t, err, tt.want)
		})
	}
}
