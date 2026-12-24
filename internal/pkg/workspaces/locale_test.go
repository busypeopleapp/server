package workspaces_test

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var workspaceColumns = []string{
	"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage",
}

// expectSetLocale expects the default language of `ws` set to French by
// `admin` in a transaction, answering `err`.
func expectSetLocale(m mocks, ws types.IDV7, admin *types.IDV7, err error) {
	m.wsSettings.On("SetTx", mock.Anything, mock.Anything, ws, []workspacesettings.Change{
		{Key: workspacesettings.DefaultLocale, Value: new("fr_FR")},
	}, admin).Return(err).Once()
}

func Test_Instance_Create_locale(t *testing.T) {
	admin := types.NewIDV7Random()
	params := workspaces.CreateParams{Name: "Toto", Slug: "toto", Locale: repository.LocaleFrFR, Admin: &admin}
	expectInsert := func(t *testing.T, m mocks) types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("Toto", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(workspaceColumns).
				AddRow(id, "Toto", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, m, id)
		expectAdminLogWorkspaceCreated(t, m, id, &admin)
		return id
	}

	t.Run("sets it before the commit", func(t *testing.T) {
		i, m := getInstance(t)
		id := expectInsert(t, m)
		expectSetLocale(m, id, &admin, nil)
		m.write.ExpectCommit()

		ws, err := i.Create(t.Context(), params)
		require.NoError(t, err)
		assert.Equal(t, id, ws.ID())
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("a failure creates nothing", func(t *testing.T) {
		i, m := getInstance(t)
		id := expectInsert(t, m)
		expectSetLocale(m, id, &admin, assert.AnError)
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), params)
		require.ErrorIs(t, err, assert.AnError)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("an unknown one is refused without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Create(t.Context(), workspaces.CreateParams{Name: "Toto", Locale: "xx_XX"})
		require.ErrorIs(t, err, workspaces.ErrInvalidLocale)
	})
}

func Test_Instance_Update_locale(t *testing.T) {
	id, admin := types.NewIDV7Random(), types.NewIDV7Random()
	params := workspaces.UpdateParams{Locale: repository.LocaleFrFR, Admin: &admin}
	expectUpdate := func(t *testing.T, m mocks) {
		t.Helper()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(m.write.NewRows(workspaceColumns).
				AddRow(id, "Toto", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, &admin)
	}

	t.Run("sets it before the commit, then drops the cached settings", func(t *testing.T) {
		i, m := getInstance(t)
		expectUpdate(t, m)
		expectSetLocale(m, id, &admin, nil)
		m.write.ExpectCommit()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id)).Return().Once()
		m.store.On("Delete", t.Context(), "workspace:slug:toto").Return().Once()
		m.wsSettings.On("Forget", mock.Anything, id).Return().Run(func(mock.Arguments) {
			assert.NoError(t, m.write.ExpectationsWereMet(), "after the commit")
		}).Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		_, err := i.Update(t.Context(), id, params)
		require.NoError(t, err)
	})

	t.Run("a failure changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectUpdate(t, m)
		expectSetLocale(m, id, &admin, assert.AnError)
		m.write.ExpectRollback()

		_, err := i.Update(t.Context(), id, params)
		require.ErrorIs(t, err, assert.AnError)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("an unknown one is refused without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Update(t.Context(), id, workspaces.UpdateParams{Locale: "xx_XX"})
		require.ErrorIs(t, err, workspaces.ErrInvalidLocale)
	})
}
