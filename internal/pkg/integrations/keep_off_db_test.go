package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_KeepIntegrationsTurnedOff_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	const log = `INSERT INTO admin_logs (action, subject_type, subject_id, metadata, created_at)
		VALUES ('update', 'workspace', $1, $2, NOW() + make_interval(secs => $3))`
	on, off := `{"setting": "integrations.enabled", "value": "true"}`, `{"setting": "integrations.enabled", "value": ""}`
	cut := `{"setting": "integrations.enabled", "value": "false", "before": "true", "reason": "plan"}`
	other := `{"setting": "integrations.max", "value": ""}`

	// What the workspaces' admins did, then what is stored before and after.
	cases := []struct {
		name          string
		logs          []string
		before, after string
	}{
		{"never set", []string{other}, "", ""},
		{"turned on, then off", []string{on, off}, "", "false"},
		{"turned off, then on", []string{on, off, on}, "true", "true"},
		{"turned on, then cut by the plan", []string{on, cut}, "true", "true"},
		{"turned off, then a plan change", []string{on, off, cut}, "", "false"},
	}
	ids := make([]types.IDV7, len(cases))
	for n, c := range cases {
		ids[n] = types.NewIDV7Random()
		exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ids[n], ids[n].String())
		for at, l := range c.logs {
			exec(log, ids[n].String(), l, at)
		}
		if c.before != "" {
			exec(`INSERT INTO workspaces_settings (workspace, "key", "value") VALUES ($1, 'integrations.enabled', $2)`,
				ids[n], c.before)
		}
	}
	if !testhelpers.RunMigration(t, tx, "20261229181408_keep_integrations_turned_off.sql") {
		t.Skip("the migration is applied: it is tested while it is not")
	}
	for n, c := range cases {
		var got string
		require.NoError(t, tx.QueryRow(t.Context(), `SELECT COALESCE((SELECT "value" FROM workspaces_settings
			WHERE workspace = $1 AND "key" = 'integrations.enabled'), '')`, ids[n]).Scan(&got))
		assert.Equal(t, c.after, got, c.name)
	}
}
