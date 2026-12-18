package oauth_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Grants(t *testing.T) {
	i, m := getInstance(t)
	ws, user, client, grant := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	other, otherGrant := types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectOAuthGrants").WithArgs(ws, user).WillReturnRows(
		pgxmock.NewRows(append(append(append(grantColumns, clientColumns...), "calls_30d"), logoStateColumns...)).
			AddRow(
				grant, client, user, ws, notes, []string{"notes:read"}, time.Now(), time.Now(), nil,
				client, "c", false, oauth.AuthNone, nil, "Notes app", "https://app.example", nil,
				[]string{"https://app.example/cb"}, nil, time.Now(),
				int64(12),
				"https://app.example", "abc123", time.Now(),
			).
			AddRow(
				otherGrant, other, user, ws, notes, []string{"notes:read"}, time.Now(), time.Now(), nil,
				other, "o", false, oauth.AuthNone, nil, "Other app", nil, nil,
				[]string{"https://other.example/cb"}, nil, time.Now(),
				int64(0),
				nil, nil, nil,
			),
	)
	got, err := i.Grants(t.Context(), ws, user)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, grant, got[0].ID)
	assert.Equal(t, notes, got[0].Resource)
	assert.Equal(t, []oauth.Scope{notesRead}, got[0].Scopes)
	assert.Equal(t, "Notes app", got[0].ClientInfo.Name)
	assert.Equal(t, "https://app.example", got[0].ClientInfo.URI)
	assert.Equal(t, "abc123", got[0].ClientInfo.LogoHash)
	assert.Equal(t, int64(12), got[0].Calls30d)
	assert.Nil(t, got[0].LastUsedAt)
	assert.Empty(t, got[1].ClientInfo.LogoHash, "nothing to fetch a logo from")
}

func Test_Instance_RevokeGrant(t *testing.T) {
	ws, user, grant := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("deletes a grant of the user", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectExec("-- name: DeleteUserOAuthGrant").WithArgs(grant, ws, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		require.NoError(t, i.RevokeGrant(t.Context(), ws, user, grant))
	})

	t.Run("a grant the user does not have", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectExec("-- name: DeleteUserOAuthGrant").WithArgs(grant, ws, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		assert.ErrorIs(t, i.RevokeGrant(t.Context(), ws, user, grant), oauth.ErrNoSuchGrant)
	})
}

func Test_Instance_Calls(t *testing.T) {
	ws, user, client, grant := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	grantRow := func() *pgxmock.Rows {
		return pgxmock.NewRows(grantColumns).AddRow(
			grant, client, user, ws, notes, []string{"notes:read"}, time.Now(), time.Now(), nil,
		)
	}

	t.Run("a page of the calls of a grant", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectOAuthGrant :one").WithArgs(grant).WillReturnRows(grantRow())
		m.read.ExpectQuery("-- name: SelectOAuthCalls").WithArgs(grant, int32(10), int32(5)).WillReturnRows(
			pgxmock.NewRows([]string{
				"id", "grant", "user", "workspace", "client", "resource", "tool", "outcome", "error_message",
				"target_type", "target_id", "target_label", "duration_ms", "created_at", "full_count",
			}).
				AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&grant), user, ws, types.NewNullIDV7FromIDV7(&client),
					notes, "get_note", oauth.OutcomeOK, nil, "note", "n1", "Groceries", int32(42), time.Now(), int64(11)).
				AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&grant), user, ws, types.NewNullIDV7FromIDV7(&client),
					notes, "delete_note", oauth.OutcomeDenied, db.NullString("read only"), nil, nil, nil, int32(3), time.Now(), int64(11)),
		)
		calls, total, err := i.Calls(t.Context(), ws, user, grant, 5, 10)
		require.NoError(t, err)
		assert.Equal(t, int64(11), total)
		require.Len(t, calls, 2)
		assert.Equal(t, &oauth.Target{Type: "note", ID: "n1", Label: "Groceries"}, calls[0].Target)
		assert.Equal(t, 42*time.Millisecond, calls[0].Duration)
		assert.Nil(t, calls[1].Target)
		assert.Equal(t, "read only", calls[1].ErrorMessage)
	})

	t.Run("a grant of another user", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectOAuthGrant :one").WithArgs(grant).WillReturnRows(grantRow())
		_, _, err := i.Calls(t.Context(), ws, types.NewIDV7Random(), grant, 5, 0)
		assert.ErrorIs(t, err, oauth.ErrNoSuchGrant)
	})
}

func Test_Instance_RecordCall(t *testing.T) {
	i, m := getInstance(t)
	g := oauth.Grant{
		ID: types.NewIDV7Random(), Client: types.NewIDV7Random(), User: types.NewIDV7Random(),
		Workspace: types.NewIDV7Random(), Resource: notes,
	}
	m.write.ExpectExec("-- name: InsertOAuthCall").
		WithArgs(types.NewNullIDV7FromIDV7(&g.ID), g.User, g.Workspace, types.NewNullIDV7FromIDV7(&g.Client), notes,
			"get_note", oauth.OutcomeOK, pgxmock.AnyArg(), db.NullString("note"), db.NullString("n1"),
			db.NullString("Groceries"), int32(42)).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	i.RecordCall(t.Context(), oauth.CallParams{
		Access: oauth.Access{Grant: g}, Tool: "get_note", Outcome: oauth.OutcomeOK,
		Target: &oauth.Target{Type: "note", ID: "n1", Label: "Groceries"}, Duration: 42 * time.Millisecond,
	})
}

func Test_Instance_CleanupOnce(t *testing.T) {
	i, m := getInstance(t)
	m.settings.On("GetUint16", mock.Anything, oauth.SettingsCategory, oauth.SettingsCallsRetentionDays).
		Return(uint16(90), nil).Once()
	m.write.ExpectExec("-- name: DeleteOAuthCallsBefore").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 3))
	m.write.ExpectExec("-- name: DeleteExpiredOAuthTokens").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 2))
	m.write.ExpectExec("-- name: DeleteUnusedOAuthClients").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	i.CleanupOnce()
}
