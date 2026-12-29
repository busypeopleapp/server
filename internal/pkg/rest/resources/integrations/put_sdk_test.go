package integrations_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/types"
)

// The SDK's bot against the server's own routes: the server adds it and sets
// it up without a browser.
func Test_Put_SDK_SQL(t *testing.T) {
	w := newSDKWorld(t)
	manifest := w.bot.URL + integration.ManifestPath
	w.exec(t, `DELETE FROM workspaces_settings WHERE workspace = $1`, w.workspace)
	state := func(id types.IDV7) (string, any) {
		var out struct {
			Integration struct {
				State   string `json:"state"`
				AddedBy any    `json:"added_by"`
			} `json:"integration"`
		}
		require.NoError(t, json.Unmarshal([]byte(w.stored(t, id)), &out))
		return out.Integration.State, out.Integration.AddedBy
	}

	// It fails once it has its credentials: they are dropped.
	w.installFailure = errors.New("no room")
	_, _, err := w.module.Put(t.Context(), w.workspace, manifest)
	var failed *module.SetupError
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, 500, failed.Status)
	list, err := w.module.List(t.Context(), w.workspace)
	require.NoError(t, err)
	require.Len(t, list, 1, "added all the same")
	id := list[0].ID
	got, addedBy := state(id)
	assert.Equal(t, "setup_pending", got)
	assert.Nil(t, addedBy)

	// The next one sets it up, and the ones after change nothing.
	w.installFailure = nil
	in, added, err := w.module.Put(t.Context(), w.workspace, manifest)
	require.NoError(t, err)
	assert.False(t, added)
	assert.True(t, in.SetUp)
	before := w.stored(t, id)
	in, added, err = w.module.Put(t.Context(), w.workspace, manifest)
	require.NoError(t, err)
	assert.False(t, added)
	assert.Equal(t, id, in.ID)
	assert.Equal(t, before, w.stored(t, id))

	// Removed by an admin, it stays removed.
	require.NoError(t, w.module.Remove(t.Context(), w.workspace, id, w.admin))
	in, added, err = w.module.Put(t.Context(), w.workspace, manifest)
	require.NoError(t, err)
	assert.False(t, added)
	assert.NotNil(t, in.RemovedAt)

	// Turned off by an admin, integrations stay off.
	_, err = w.tx.Exec(t.Context(), `DELETE FROM integrations WHERE id = $1`, id)
	require.NoError(t, err)
	w.exec(t, `UPDATE workspaces_settings SET "value" = 'false' WHERE workspace = $1`, w.workspace)
	_, _, err = w.module.Put(t.Context(), w.workspace, manifest)
	require.ErrorIs(t, err, module.ErrUnavailable)
	list, err = w.module.List(t.Context(), w.workspace)
	require.NoError(t, err)
	assert.Empty(t, list)
}
