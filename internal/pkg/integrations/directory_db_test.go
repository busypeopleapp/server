package integrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	integrationsMocks "busypeople.tech/server/testhelpers/mocks/internals/integrations"
)

func Test_Directory_CallBots_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261226150008_add_bots_to_calls.sql")
	ws := types.NewIDV7Random()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	user := func(kind string) types.IDV7 {
		id := types.NewIDV7Random()
		exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, $3)`,
			id, id.String()+"@busy.test", kind)
		return id
	}
	bot := func(events, state, secret string, removed bool) types.IDV7 {
		id := user("bot")
		exec(`INSERT INTO integrations (workspace, bot, manifest_url, handle, manifest, manifest_digest, state,
			secret_hash, removed_at) VALUES ($1, $2, $3, $4, $5, 'x', $6, NULLIF($7::TEXT, '')::BYTEA,
			CASE WHEN $8 THEN NOW() END)`, ws, id, "https://bot.example.com/"+id.String(), id.String()[24:],
			`{"name": "Bot", "scopes": ["calls:read"], "events": [`+events+`]}`, state, secret, removed)
		return id
	}
	const invited = `"call.invited"`
	person, joins := user("person"), bot(invited, "active", "s", false)
	others := []types.IDV7{
		person,
		bot("", "active", "s", false),
		bot(invited, "setup_pending", "", false),
		bot(invited, "active", "s", true),
	}

	p, s, w := integrationsMocks.NewPlans(
		t,
	), integrationsMocks.NewSettings(
		t,
	), integrationsMocks.NewWorkspaceSettings(
		t,
	)
	d := integrations.NewDirectory(p, s, w, "https://api.example.com/", db.NewDB(tx, tx), zap.NewNop())
	on := true
	s.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
		Return(true, nil).
		Maybe()
	p.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Maybe()
	w.EXPECT().Bool(mock.Anything, ws, integrations.WorkspaceEnabled).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (bool, error) { return on, nil }).Maybe()

	got, err := d.CallBots(t.Context(), ws, append(others, joins), tx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, joins, got[joins].Bot)
	got, err = d.CallBots(t.Context(), types.NewIDV7Random(), []types.IDV7{joins})
	require.NoError(t, err)
	assert.Empty(t, got, "of another workspace")
	got, err = d.CallBots(t.Context(), ws, nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	in, err := d.CallBot(t.Context(), ws, joins)
	require.NoError(t, err)
	assert.Equal(t, joins, in.Bot)
	for _, id := range others {
		_, err = d.CallBot(t.Context(), ws, id)
		require.ErrorIs(t, err, integrations.ErrCannotJoinCalls)
	}

	in, err = d.BotIntegration(t.Context(), ws, joins, tx)
	require.NoError(t, err)
	assert.Equal(t, joins, in.Bot)
	in, err = d.BotIntegration(t.Context(), ws, others[2])
	require.NoError(t, err)
	assert.False(t, in.SetUp, "given whatever its state")
	for _, id := range []types.IDV7{person, others[3]} {
		_, err = d.BotIntegration(t.Context(), ws, id)
		require.ErrorIs(t, err, integrations.ErrNoSuchIntegration, "a person, a removed bot")
	}
	require.NoError(t, d.Availability(t.Context(), ws))

	on = false
	require.ErrorIs(t, d.Availability(t.Context(), ws), integrations.ErrUnavailable)
	_, err = d.CallBot(t.Context(), ws, joins)
	require.ErrorIs(t, err, integrations.ErrCannotJoinCalls, "integrations are off")

	assert.Empty(t, d.LogoURL(in.ID, ""))
	logo := d.LogoURL(in.ID, "abc")
	assert.Contains(t, logo, "https://api.example.com/")
	assert.NotContains(t, logo, "com//")
	assert.Contains(t, logo, in.ID.String())
}
