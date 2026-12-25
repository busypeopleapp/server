package callnodes_test

import (
	"bytes"
	"crypto/sha256"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	callnodesMocks "busypeople.tech/server/testhelpers/mocks/internals/callnodes"
)

// keysLock names the lock of the changes of the keys.
const keysLock = "callnodes.keys"

var sensitiveKey = bytes.Repeat([]byte{7}, 32)

type mocks struct {
	adminLogs *callnodesMocks.AdminLogs
	settings  *callnodesMocks.Settings
	broker    *callnodesMocks.Broker
	write     pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*callnodes.Instance, *mocks) {
	t.Helper()
	handler, _, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs: callnodesMocks.NewAdminLogs(t),
		settings:  callnodesMocks.NewSettings(t),
		broker:    callnodesMocks.NewBroker(t),
		write:     write,
	}
	m.expectChange()
	return callnodes.New(m.adminLogs, m.settings, m.broker, handler, sensitiveKey, zap.NewNop()), m
}

// getSQLInstance is an instance on a real database, whose changes are
// rolled back.
func getSQLInstance(t testing.TB) (*callnodes.Instance, *mocks, pgx.Tx) {
	t.Helper()
	tx := testhelpers.RealDBTx(t, "20261224170120_create_calls_nodes.sql")
	m := &mocks{
		adminLogs: callnodesMocks.NewAdminLogs(t),
		settings:  callnodesMocks.NewSettings(t),
		broker:    callnodesMocks.NewBroker(t),
	}
	m.expectChange()
	return callnodes.New(m.adminLogs, m.settings, m.broker, db.NewDB(tx, tx), sensitiveKey, zap.NewNop()), m, tx
}

// expectChange stages the message that tells the API instances of a change.
func (m *mocks) expectChange() {
	m.broker.On("Publish", mock.Anything, broker.ChannelSettings, messages.NewCallNodesChanged(), mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
}

// expectTURNSecret stages the reads of the TURN secret.
func (m *mocks) expectTURNSecret(secret string) {
	m.settings.On("GetString", mock.Anything, callnodes.TURNSecretCategory, callnodes.TURNSecretKey, true).
		Return(secret, nil)
}

// expectLog stages the admin log entry of a change, whose metadata include
// some.
func (m *mocks) expectLog(
	action repository.AdminLogAction,
	subject repository.AdminLogSubjectType,
	metadata map[string]string,
) {
	m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
		for k, v := range metadata {
			if p.Metadata[k] != v {
				return false
			}
		}
		return p.Action == action && p.SubjectType == subject
	}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
}

var nodeColumns = []string{
	"id", "kind", "name", "embedded", "url", "turn_urls", "region", "capacity", "state", "state_changed_at",
	"from_init", "key_hash", "next_key_hash", "session", "boot_id", "previous_boot_id", "key_conflict_at",
	"last_seen_at", "down_since", "health_checked_at", "acked_key", "status", "created_at",
}

// nodeValues are the columns of a node.
func nodeValues(n *repository.CallsNode) []any {
	return []any{
		n.ID, n.Kind, n.Name, n.Embedded, n.Url, n.TurnUrls, n.Region, n.Capacity, n.State, n.StateChangedAt,
		n.FromInit, n.KeyHash, n.NextKeyHash, n.Session, n.BootID, n.PreviousBootID, n.KeyConflictAt,
		n.LastSeenAt, n.DownSince, n.HealthCheckedAt, n.AckedKey, n.Status, n.CreatedAt,
	}
}

// sfuNode is a stored SFU, up and active.
func sfuNode() *repository.CallsNode {
	now := time.Now()
	return &repository.CallsNode{
		ID: types.NewIDV7Random(), Kind: repository.CallNodeKindSfu, Name: "calls-1",
		Url: db.FromString("wss://sfu.example.test/"), TurnUrls: []string{}, Capacity: 100,
		State: repository.CallNodeStateActive, StateChangedAt: now.Add(-time.Hour), KeyHash: hash("old"),
		LastSeenAt: db.FromTime(now), Status: []byte(`{}`), CreatedAt: now,
	}
}

// turnNode is a stored TURN server, up and active.
func turnNode() *repository.CallsNode {
	n := sfuNode()
	n.Kind, n.Name, n.Url = repository.CallNodeKindTurn, "turn-1", db.NullString("")
	n.TurnUrls = []string{"turn:turn.example.test:3478?transport=udp"}
	return n
}

// expectRead stages the read of a node with its calls, without embedded
// SFU.
func (m *mocks) expectRead(n *repository.CallsNode, calls, members, guests int64) {
	m.write.ExpectQuery("-- name: SelectCallNodes :many").WithArgs(anyArgs(7)...).WillReturnRows(
		pgxmock.NewRows(append(slices.Clone(nodeColumns), "calls", "member_devices", "guest_devices", "full_count")).
			AddRow(append(nodeValues(n), calls, members, guests, int64(1))...))
	m.write.ExpectQuery("-- name: SelectEmbeddedCallNode :one").WillReturnError(pgx.ErrNoRows)
}

func (m *mocks) expectLock(n *repository.CallsNode) {
	m.write.ExpectQuery("-- name: SelectCallNodeForUpdate :one").WithArgs(n.ID).
		WillReturnRows(pgxmock.NewRows(nodeColumns).AddRow(nodeValues(n)...))
}

// expectCalls stages the read of the calls going on on a node.
func (m *mocks) expectCalls(n *repository.CallsNode, ws types.IDV7, calls ...types.IDV7) {
	rows := pgxmock.NewRows([]string{"workspace", "id"})
	for _, call := range calls {
		rows.AddRow(ws, call)
	}
	m.write.ExpectQuery("-- name: SelectOngoingCallsOfNode :many").WithArgs(n.ID).WillReturnRows(rows)
}

// anyArgs accepts any n arguments of a query.
func anyArgs(n int) []any {
	return slices.Repeat([]any{pgxmock.AnyArg()}, n)
}

// hash is what the database holds of a node key.
func hash(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}
