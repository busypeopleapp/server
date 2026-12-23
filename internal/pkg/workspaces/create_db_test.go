package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// Test_InsertWorkspace_Storage_SQL covers the storage of a new workspace,
// and a description emptied later.
func Test_InsertWorkspace_Storage_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, noStorageMigration)
	ctx := t.Context()
	q := repository.New(tx)
	storage := func(isDefault bool) types.NullIDV7 {
		id := types.NewIDV7Random()
		_, err := tx.Exec(ctx, `INSERT INTO storages (id, name, type, is_default)
			VALUES ($1, $2, 'local', $3)`, id, id.String(), isDefault)
		require.NoError(t, err)
		return types.NewNullIDV7FromIDV7(&id)
	}
	_, err := tx.Exec(ctx, `UPDATE storages SET is_default = FALSE`)
	require.NoError(t, err)
	byDefault, other := storage(true), storage(false)

	for name, tc := range map[string]struct {
		given     types.NullIDV7
		noStorage bool
		want      types.NullIDV7
	}{
		"none given: the default one": {want: byDefault},
		"the one given":               {given: other, want: other},
		"no storage asked":            {noStorage: true},
	} {
		t.Run(name, func(t *testing.T) {
			row, errInsert := q.InsertWorkspace(ctx, &repository.InsertWorkspaceParams{
				Name: "W", Slug: types.NewIDV7Random().String(), Description: db.FromString("About"),
				Storage: tc.given, NoStorage: tc.noStorage,
			})
			require.NoError(t, errInsert)
			assert.Equal(t, tc.want, row.Storage)
			assert.Equal(t, tc.noStorage, row.NoStorage)

			row, errInsert = q.UpdateWorkspace(ctx, &repository.UpdateWorkspaceParams{ID: row.ID})
			require.NoError(t, errInsert)
			assert.Equal(t, "About", row.Description.String, "not given: unchanged")
			row, errInsert = q.UpdateWorkspace(ctx, &repository.UpdateWorkspaceParams{
				ID: row.ID, Description: db.FromStringPTR(new("")),
			})
			require.NoError(t, errInsert)
			assert.Empty(t, row.Description.String)
		})
	}
}
