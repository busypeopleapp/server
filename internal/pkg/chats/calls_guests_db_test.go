package chats_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_GuestsInCalls_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err, sql)
	}
	ws, ada, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	channel, call, guest := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	exec(`INSERT INTO chats (id, workspace, kind, visibility, name) VALUES ($1, $2, 'channel', 'public', 'x')`,
		channel, ws)
	for _, u := range []types.IDV7{ada, bob} {
		exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			u, u.String()+"@busy.test")
		exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, u, ws)
		exec(`INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, ws, channel, u)
	}
	exec(`INSERT INTO chats_calls (workspace, id, chat, kind, started_by, started_at)
		VALUES ($1, $2, $3, 'video', $4, NOW() - INTERVAL '5 minutes')`, ws, call, channel, ada)
	exec(`INSERT INTO guests (workspace, id, email) VALUES ($1, $2, 'cleo@example.com')`, ws, guest)

	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	m.workspaces.On("Get", mock.Anything, ws).Return(testhelpers.GetTestWorkspace(t), nil).Maybe()
	m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceCallMaxParticipants).Return(int64(2), nil).Maybe()
	for _, key := range []settings.Key{
		chats.SettingsCallSFUURL, chats.SettingsCallSFUSecret, chats.SettingsCallICEURLs, chats.SettingsCallTURNSecret,
	} {
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, key).Return("secret", nil).Maybe()
	}
	var events []messages.Message
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			msg, _ := args.Get(2).(messages.Message)
			events = append(events, msg)
		}).Return(types.NewIDV7Random(), nil)
	m.broker.EXPECT().Flush(mock.Anything, mock.Anything).Maybe()
	m.broker.EXPECT().Flush(mock.Anything, mock.Anything, mock.Anything).Maybe()
	join := func() (chats.CallAccess, error) {
		return i.JoinCallAsGuest(ctx, ws, call, chats.CallGuest{ID: guest, Name: "Cleo"}, "web")
	}

	_, err := i.HostedCall(ctx, ws, channel, call, chats.Actor{User: bob})
	require.ErrorIs(t, err, chats.ErrNotCallStarter)
	hosted, err := i.HostedCall(ctx, ws, channel, call, chats.Actor{User: ada})
	require.NoError(t, err)
	assert.Nil(t, hosted.EndedAt)
	_, err = join()
	require.ErrorIs(t, err, chats.ErrNobodyInCall)

	exec(`INSERT INTO chats_calls_participants (workspace, "call", "user", device) VALUES ($1, $2, $3, 'web')`,
		ws, call, ada)
	access, err := join()
	require.NoError(t, err)
	require.NotNil(t, access.SFU)
	claims, err := chats.VerifyRoomToken("secret", access.SFU.Token, time.Now())
	require.NoError(t, err)
	assert.True(t, claims.Guest)
	assert.Equal(t, guest, claims.User)
	assert.NotZero(t, claims.IssuedAt)
	assert.WithinDuration(t, time.Now().Add(chats.GuestCallAccessTTL), access.SFU.ExpiresAt, time.Minute)
	require.Len(t, access.Call.Participants, 2)
	assert.Equal(t, "Cleo", access.Call.Participants[1].Name)
	assert.True(t, access.Call.Participants[1].External)
	require.Len(t, events, 1)

	// Again: in already, nothing to tell.
	_, err = join()
	require.NoError(t, err)
	assert.Len(t, events, 1)

	// Guests count in the size of the call.
	_, err = i.JoinCall(ctx, ws, channel, call, "web", chats.Actor{User: bob})
	require.ErrorIs(t, err, chats.ErrCallFull)

	// 3 devices at most, each told to the SFU when it leaves.
	guestOn := chats.CallGuest{ID: guest, Name: "Cleo"}
	for _, device := range []string{"b", "c"} {
		_, err = i.JoinCallAsGuest(ctx, ws, call, guestOn, device)
		require.NoError(t, err)
	}
	_, err = i.JoinCallAsGuest(ctx, ws, call, guestOn, "d")
	require.ErrorIs(t, err, chats.ErrCallFull)
	_, err = i.JoinCallAsGuest(ctx, ws, call, guestOn, "c")
	require.NoError(t, err, "in already")
	events = nil
	for _, device := range []string{"b", "c"} {
		require.NoError(t, i.LeaveCallAsGuest(ctx, ws, call, guest, device))
	}
	require.Len(t, events, 4)
	gone, ok := events[1].(*messages.CallGuestRemoved)
	require.True(t, ok)
	assert.Equal(t, "b", gone.Device)
	assert.GreaterOrEqual(t, gone.LeftAt, claims.IssuedAt)
	require.NoError(t, i.LeaveCallAsGuest(ctx, ws, call, guest, "b"))
	require.Len(t, events, 4, "gone already")
	events = events[:1]

	// Removed: told to the members and to the SFU.
	require.NoError(t, i.RemoveCallGuest(ctx, ws, call, guest))
	require.Len(t, events, 3)
	assert.Equal(t, &messages.CallGuestRemoved{WorkspaceID: ws, CallID: call, GuestID: guest}, events[2])
	require.NoError(t, i.RemoveCallGuest(ctx, ws, call, guest))
	require.Len(t, events, 4, "the SFU again, as they may have a token left")

	// The last member leaving ends the call, guest in it or not. Its
	// message counts the guests without naming them.
	message := types.NewIDV7Random()
	exec(`INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, payload)
		VALUES ($1, $2, $3, 1, $4, 'call', '{}')`, ws, message, channel, ada)
	exec(`UPDATE chats_calls SET message = $1 WHERE id = $2`, message, call)
	// NOW() does not move within the transaction of the test.
	exec(`UPDATE chats_calls_guests SET joined_at = joined_at - INTERVAL '1 minute'`)
	_, err = join()
	require.NoError(t, err)
	require.NoError(t, i.LeaveCall(ctx, ws, channel, call, "web", chats.Actor{User: ada}))
	_, err = join()
	require.ErrorIs(t, err, chats.ErrCallEnded)
	ended, err := i.GuestCall(ctx, ws, call)
	require.NoError(t, err)
	assert.NotNil(t, ended.EndedAt)
	for _, p := range ended.Participants {
		assert.NotNil(t, p.LeftAt)
	}
	var payload struct {
		People []types.IDV7 `json:"people"`
		Guests int          `json:"guests"`
	}
	var raw []byte
	require.NoError(t, tx.QueryRow(ctx, `SELECT payload FROM chats_messages WHERE id = $1`, message).Scan(&raw))
	require.NoError(t, json.Unmarshal(raw, &payload))
	assert.Equal(t, []types.IDV7{ada}, payload.People)
	assert.Equal(t, 1, payload.Guests)
	assert.NotContains(t, string(raw), "Cleo")

	exec(`UPDATE chats SET visibility = 'closed' WHERE id = $1`, channel)
	_, err = i.GuestCall(ctx, ws, call)
	require.ErrorIs(t, err, chats.ErrNotPublicChannel)
	_, err = i.HostedCall(ctx, ws, channel, call, chats.Actor{User: ada})
	require.ErrorIs(t, err, chats.ErrNotPublicChannel)
}

func Test_SweepCalls_WaitsForGuests_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err, sql)
	}
	ws, channel, call := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	exec(`INSERT INTO chats (id, workspace, kind, visibility, name) VALUES ($1, $2, 'channel', 'public', 'x')`,
		channel, ws)
	exec(`INSERT INTO chats_calls (workspace, id, chat, kind, started_at)
		VALUES ($1, $2, $3, 'video', NOW() - INTERVAL '5 minutes')`, ws, call, channel)
	exec(`INSERT INTO guests (workspace, email) VALUES ($1, 'cleo@example.com')`, ws)
	exec(`INSERT INTO guests_invitations (workspace, email, "call", token_hash, expires_at)
		VALUES ($1, 'cleo@example.com', $2, 'x', NOW() + INTERVAL '1 hour')`, ws, call)
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.broker.EXPECT().Flush(mock.Anything, mock.Anything).Maybe()

	ended := func() bool {
		t.Helper()
		_, err := i.SweepCalls(ctx, time.Now())
		require.NoError(t, err)
		var out bool
		require.NoError(
			t,
			tx.QueryRow(ctx, `SELECT ended_at IS NOT NULL FROM chats_calls WHERE id = $1`, call).Scan(&out),
		)
		return out
	}
	assert.False(t, ended(), "someone invited by email is awaited")
	exec(`UPDATE guests_invitations SET revoked_at = NOW() WHERE workspace = $1`, ws)
	assert.True(t, ended())
}
