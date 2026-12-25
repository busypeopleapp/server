package callnodes_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/sealed"
)

var keyColumns = []string{"id", "kind", "secret", "public", "created_at", "valid_until"}

// expectRing stages the read of the keys of a kind and of its nodes.
func (m *mocks) expectRing(kind repository.CallKeyKind, keys *pgxmock.Rows, nodes ...*repository.CallsNode) {
	m.write.ExpectQuery("-- name: SelectCallKeys :many").WithArgs(kind).WillReturnRows(keys)
	rows := pgxmock.NewRows(nodeColumns)
	for _, n := range nodes {
		rows.AddRow(nodeValues(n)...)
	}
	m.write.ExpectQuery("-- name: SelectCallNodesOfKind :many").WithArgs(anyArgs(1)...).WillReturnRows(rows)
}

func Test_TURNSecretSetting(t *testing.T) {
	assert.Equal(t, chats.SettingsCategory, callnodes.TURNSecretCategory)
	assert.Equal(t, chats.SettingsCallTURNSecret, callnodes.TURNSecretKey)
}

func Test_KeyStates(t *testing.T) {
	i, m := getInstance(t)
	m.expectTURNSecret("set")
	created := time.Now().Add(-time.Hour)
	// Only the nodes in service count: neither the one never connected nor
	// the lost one.
	holds, waits, down, registered, lost := sfuNode(), sfuNode(), sfuNode(), sfuNode(), sfuNode()
	holds.AckedKey, waits.AckedKey = db.FromString("r2"), db.FromString("r1")
	waits.Name, down.Name = "waits", "down"
	down.LastSeenAt = db.FromTime(time.Now().Add(-time.Minute))
	registered.LastSeenAt = pgtype.Timestamptz{}
	lost.DownSince = db.FromTime(time.Now().Add(-time.Hour))
	m.expectRing(repository.CallKeyKindRoom, pgxmock.NewRows(keyColumns).
		AddRow("r2", repository.CallKeyKindRoom, "x", []byte{1}, created, pgtype.Timestamptz{}).
		AddRow("r1", repository.CallKeyKindRoom, "x", []byte{1}, created.Add(-time.Hour), pgtype.Timestamptz{}),
		holds, waits, down, registered, lost)

	states, err := i.KeyStates(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []callnodes.KeyState{
		{
			Kind: repository.CallKeyKindRoom, Rotatable: true, ID: new("r2"), CreatedAt: &created,
			NextRotationAt: new(created.Add(callnodes.KeyRotation)), Rotating: new(true),
			WaitingNodes: []callnodes.NodeRef{{ID: waits.ID, Name: "waits"}, {ID: down.ID, Name: "down"}},
		},
		{Kind: repository.CallKeyKindTurn},
	}, states)
}

func Test_RotateKey_refuses(t *testing.T) {
	t.Run("the TURN secret of an admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectTURNSecret("set")
		_, err := i.RotateKey(t.Context(), repository.CallKeyKindTurn, true, nil)
		require.ErrorIs(t, err, callnodes.ErrTURNSecretSet)
	})

	t.Run("a key that is rotating", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockCalls :exec").
			WithArgs(keysLock).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.expectRing(repository.CallKeyKindRoom, pgxmock.NewRows(keyColumns).
			AddRow("r2", repository.CallKeyKindRoom, "x", []byte{1}, time.Now(), pgtype.Timestamptz{}), sfuNode())
		m.write.ExpectRollback()

		_, err := i.RotateKey(t.Context(), repository.CallKeyKindRoom, false, nil)
		require.ErrorIs(t, err, callnodes.ErrKeyRotating)
	})
}

func Test_Keys_refusesAnotherSensitiveKey(t *testing.T) {
	i, m := getInstance(t)
	secret, err := sealed.Seal(make([]byte, 32), make([]byte, 32))
	require.NoError(t, err)
	m.write.ExpectQuery("-- name: SelectCallKeys :many").
		WithArgs(anyArgs(1)...).
		WillReturnRows(pgxmock.NewRows(keyColumns).
			AddRow("r1", repository.CallKeyKindRoom, secret, []byte{1}, time.Now(), pgtype.Timestamptz{}))

	_, err = i.Keys(t.Context(), repository.CallKeyKindRoom)
	require.ErrorIs(t, err, sealed.ErrCiphertext)
}
