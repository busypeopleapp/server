package workspaces_test

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Workspace_Name(t *testing.T) {
	ws, _ := getWorkspace(t)
	assert.Equal(t, "Test Workspace", ws.Name())
}

func Test_Workspace_NullID(t *testing.T) {
	ws, _ := getWorkspace(t)
	nullID := ws.NullID()
	assert.True(t, nullID.Valid)
	assert.Equal(t, ws.ID(), nullID.IDV7)
}

func Test_Workspace_State(t *testing.T) {
	i, _ := getInstance(t)
	locked := i.WorkspaceFromDB(repository.Workspace{State: repository.WorkspaceStateLocked})
	assert.Equal(t, repository.WorkspaceStateLocked, locked.State())
	// A workspace cached before states existed is active.
	assert.Equal(t, repository.WorkspaceStateActive, i.WorkspaceFromDB(repository.Workspace{}).State())
}

func Test_Workspace_URL(t *testing.T) {
	ws, mk := getWorkspace(t)

	t.Run("happy path", func(t *testing.T) {
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(true, nil).
			Once()
		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("test.com", nil).
			Once()

		url, err := ws.URL(t.Context())
		require.NoError(t, err)
		require.Equal(t, "http://test-slug.test.com", url)
	})

	t.Run("failed to get insecure", func(t *testing.T) {
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(true, assert.AnError).
			Once()

		url, err := ws.URL(t.Context())
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get insecure mode setting")
		assert.Empty(t, url)
	})

	t.Run("failed to get domain", func(t *testing.T) {
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(true, nil).
			Once()
		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("", assert.AnError).
			Once()

		url, err := ws.URL(t.Context())
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get app domain setting")
		assert.Empty(t, url)
	})
}

func Test_Workspace_Update(t *testing.T) {
	wsDB := testhelpers.GetTestDBWorkspace(t)
	id := wsDB.ID

	t.Run("happy path updates instance in place", func(t *testing.T) {
		ws, mk := getWorkspace(t)

		mk.write.ExpectBegin()
		mk.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("Updated Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				mk.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Updated Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, mk, id)
		expectAdminLogWorkspaceUpdated(t, mk, id, nil)
		mk.write.ExpectCommit()

		mk.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		mk.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, id)

		err := ws.Update(t.Context(), workspaces.UpdateParams{
			Name: new("Updated Name"),
		})
		require.NoError(t, err)
		assert.Equal(t, "Test Workspace", ws.Name())
		assert.Equal(t, id, ws.ID())
	})

	t.Run("error propagates", func(t *testing.T) {
		ws, mk := getWorkspace(t)

		mk.write.ExpectBegin()
		mk.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnError(assert.AnError)
		mk.write.ExpectRollback()

		err := ws.Update(t.Context(), workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update workspace")
	})
}
