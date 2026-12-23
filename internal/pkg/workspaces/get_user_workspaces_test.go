package workspaces_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var userWorkspacesColumns = []string{
	"id",
	"name",
	"slug",
	"description",
	"storage",
	"deleted_at",
	"state",
	"external_id",
	"owner",
	"no_storage",
	"quota",
}

func Test_Instance_GetUserWorkspaces(t *testing.T) {
	t.Run("happy path with results", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()
		ws := testhelpers.GetTestDBWorkspace(t)

		m.read.ExpectQuery("-- name: SelectUserWorkspaces").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows(userWorkspacesColumns).
				AddRow(ws.ID.String(), ws.Name, ws.Slug, ws.Description, types.NullIDV7{}, nil, "locked", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{}),
			).Times(1)

		res, err := i.GetUserWorkspaces(t.Context(), userID)
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, ws.ID.String(), res[0].ID().String())
		assert.Equal(t, ws.Slug, res[0].Slug())
		assert.Equal(t, repository.WorkspaceStateLocked, res[0].State())
	})

	t.Run("happy path no results", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserWorkspaces").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows(userWorkspacesColumns)).Times(1)

		res, err := i.GetUserWorkspaces(t.Context(), userID)
		require.NoError(t, err)
		assert.Empty(t, res)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserWorkspaces").
			WithArgs(userID).
			WillReturnError(assert.AnError)

		res, err := i.GetUserWorkspaces(t.Context(), userID)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, res)
	})
}
