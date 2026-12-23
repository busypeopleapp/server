package workspaces_test

import (
	"testing"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

var externalColumns = []string{
	"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage", "plan",
}

func Test_Instance_GetByExternalID(t *testing.T) {
	t.Run("returns the workspace with its external id and owner", func(t *testing.T) {
		i, m := getInstance(t)
		id, owner := types.NewIDV7Random(), types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectWorkspaceByExternalID").
			WithArgs("acme").
			WillReturnRows(pgxmock.NewRows(externalColumns).AddRow(
				id, "Acme", "acme", pgtype.Text{}, types.NullIDV7{}, nil, "locked",
				db.FromString("acme"), types.NullIDV7{IDV7: owner, Valid: true}, false, types.NullIDV7{},
			))

		ws, err := i.GetByExternalID(t.Context(), "acme")
		require.NoError(t, err)
		assert.Equal(t, id, ws.ID())
		assert.Equal(t, new("acme"), ws.ExternalID())
		assert.Equal(t, types.NullIDV7{IDV7: owner, Valid: true}, ws.Owner())
		assert.Equal(t, repository.WorkspaceStateLocked, ws.State())
	})

	t.Run("unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspaceByExternalID").
			WithArgs("acme").
			WillReturnRows(pgxmock.NewRows(externalColumns))

		_, err := i.GetByExternalID(t.Context(), "acme")
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspaceByExternalID").
			WithArgs("acme").
			WillReturnError(assert.AnError)

		_, err := i.GetByExternalID(t.Context(), "acme")
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_IsManaged(t *testing.T) {
	id := types.NewIDV7Random()
	for name, tc := range map[string]struct {
		externalID pgtype.Text
		want       bool
	}{
		"managed": {db.FromString("acme"), true},
		"local":   {pgtype.Text{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.read.ExpectQuery("-- name: SelectWorkspaceExternalID").
				WithArgs(id).
				WillReturnRows(pgxmock.NewRows([]string{"external_id"}).AddRow(tc.externalID))

			got, err := i.IsManaged(t.Context(), id)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspaceExternalID").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"external_id"}))

		_, err := i.IsManaged(t.Context(), id)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspaceExternalID").
			WithArgs(id).
			WillReturnError(assert.AnError)

		_, err := i.IsManaged(t.Context(), id)
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_SetOwner(t *testing.T) {
	id, owner := types.NewIDV7Random(), types.NullIDV7{IDV7: types.NewIDV7Random(), Valid: true}

	t.Run("sets it and drops the caches", func(t *testing.T) {
		i, m := getInstance(t)
		ws := i.WorkspaceFromDB(repository.Workspace{ID: id, Name: "Acme", Slug: "acme"})
		m.write.ExpectExec("-- name: SetWorkspaceOwner").
			WithArgs(owner, id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.store.On("Delete", mock.Anything, "workspace:id:"+id.String()).Return().Once()
		m.store.On("Delete", mock.Anything, "workspace:slug:acme").Return().Once()

		require.NoError(t, i.SetOwner(t.Context(), ws, owner))
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		ws := i.WorkspaceFromDB(repository.Workspace{ID: id, Name: "Acme", Slug: "acme"})
		m.write.ExpectExec("-- name: SetWorkspaceOwner").
			WithArgs(owner, id).
			WillReturnError(assert.AnError)

		require.ErrorIs(t, i.SetOwner(t.Context(), ws, owner), db.ErrDB)
	})
}

func Test_Instance_Create_usedExternalID(t *testing.T) {
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: InsertWorkspace").
		WithArgs("Acme", "acme", pgtype.Text{}, false, types.NullIDV7{}, db.FromString("acme")).
		WillReturnError(&pgconn.PgError{Code: pgerrcode.UniqueViolation, ConstraintName: "workspaces_external_id_index"})
	m.write.ExpectRollback()

	ws, err := i.Create(t.Context(), workspaces.CreateParams{Name: "Acme", Slug: "acme", ExternalID: new("acme")})
	assert.Nil(t, ws)
	require.ErrorIs(t, err, workspaces.ErrUsedExternalID)
}
