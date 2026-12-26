package chats_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

// placeCalls registers an SFU on a real database, where the calls are
// placed. The tokens are the claims, read by claimsOf.
func placeCalls(t *testing.T, m *mocks, tx pgx.Tx) types.IDV7 {
	t.Helper()
	node := types.NewIDV7Random()
	_, err := tx.Exec(t.Context(), `INSERT INTO calls_nodes (id, kind, name, url, capacity, key_hash)
		VALUES ($1, 'sfu', $2, 'wss://sfu.test', 10, $3)`, node, node.String(), []byte(node.String()))
	require.NoError(t, err)
	m.callNodes.EXPECT().Place(mock.Anything, mock.Anything).Return(&node, nil).Maybe()
	m.callNodes.EXPECT().Access(mock.Anything, node, mock.Anything).
		RunAndReturn(func(_ context.Context, _ types.IDV7, c roomtoken.Claims) (callnodes.RoomAccess, error) {
			c.Node = node
			token, tokenErr := json.Marshal(c)
			return callnodes.RoomAccess{URL: "wss://sfu.test", Token: string(token), Bots: true}, tokenErr
		}).Maybe()
	m.callNodes.EXPECT().TakesBots(mock.Anything, node).Return(true, nil).Maybe()
	expectNoTURN(m)
	return node
}

// expectNoTURN stages an instance without TURN server.
func expectNoTURN(m *mocks) {
	m.callNodes.EXPECT().TURNServers(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(callnodes.TURNAccess{}, nil).Maybe()
}

func claimsOf(t *testing.T, a chats.CallAccess) roomtoken.Claims {
	t.Helper()
	require.NotNil(t, a.SFU)
	var c roomtoken.Claims
	require.NoError(t, json.Unmarshal([]byte(a.SFU.Token), &c))
	return c
}

func Test_CallNodeLost_SQL(t *testing.T) {
	f := newEventCalls(t)
	a := f.start(t, nil, f.ada)
	var node types.NullIDV7
	require.NoError(t, f.tx.QueryRow(t.Context(), `SELECT node FROM chats_calls WHERE workspace = $1 AND id = $2`,
		f.ws, a.Call.ID).Scan(&node))
	assert.Equal(t, f.node, node.IDV7, "the call is saved with its SFU")
	f.live(t)

	env, err := messages.NewEnvelope(string(broker.ChannelNormal), messages.NewCallNodeLost(f.ws, a.Call.ID),
		types.NullIDV7{})
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, f.HandleCallNodeLost(t.Context(), f.tx, env), "again, as messages may come twice")
	}
	assert.Empty(t, f.ongoing(t, f.event))
	assert.Equal(t, []string{"sfu empty", chats.EventEventCallEnded}, f.live(t))
}
