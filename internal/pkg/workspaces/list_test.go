package workspaces_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var workspaceListColumns = []string{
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
	"full_count",
}

func Test_Instance_List(t *testing.T) {
	i, mocks := getInstance(t)

	t.Run("happy path no results", func(t *testing.T) {
		mocks.read.ExpectQuery("-- name: SelectWorkspaces").
			WithArgs(int32(20), int32(0), pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(workspaceListColumns)).Times(1)

		res, count, err := i.List(t.Context(), workspaces.ListParams{Limit: 20})
		require.NoError(t, err)
		assert.Empty(t, res)
		assert.Equal(t, int64(0), count)
	})

	t.Run("happy path with results", func(t *testing.T) {
		ws := testhelpers.GetTestDBWorkspace(t)

		mocks.read.ExpectQuery("-- name: SelectWorkspaces").
			WithArgs(int32(1), int32(0), pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(workspaceListColumns).
				AddRow(ws.ID.String(), ws.Name, ws.Slug, ws.Description, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{}, int64(5)),
			).Times(1)

		res, count, err := i.List(t.Context(), workspaces.ListParams{Limit: 1})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, ws.ID.String(), res[0].ID().String())
		assert.Equal(t, int64(5), count)
	})

	t.Run("happy path with name filter", func(t *testing.T) {
		ws := testhelpers.GetTestDBWorkspace(t)

		mocks.read.ExpectQuery("-- name: SelectWorkspaces").
			WithArgs(int32(1), int32(0), db.FromString("coucou"), pgtype.Text{}, pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(workspaceListColumns).
				AddRow(ws.ID.String(), ws.Name, ws.Slug, ws.Description, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{}, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), workspaces.ListParams{Limit: 1, Name: new("coucou")})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("happy path with slug filter", func(t *testing.T) {
		ws := testhelpers.GetTestDBWorkspace(t)

		mocks.read.ExpectQuery("-- name: SelectWorkspaces").
			WithArgs(int32(1), int32(0), pgtype.Text{}, db.FromString("test-slug"), pgtype.Bool{}).
			WillReturnRows(pgxmock.NewRows(workspaceListColumns).
				AddRow(ws.ID.String(), ws.Name, ws.Slug, ws.Description, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false, types.NullIDV7{}, int64(1)),
			).Times(1)

		res, count, err := i.List(t.Context(), workspaces.ListParams{Limit: 1, Slug: new("test-slug")})
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, int64(1), count)
	})

	t.Run("deleted filter", func(t *testing.T) {
		for _, deleted := range []bool{true, false} {
			mocks.read.ExpectQuery("-- name: SelectWorkspaces").
				WithArgs(int32(20), int32(0), pgtype.Text{}, pgtype.Text{}, db.FromBool(deleted)).
				WillReturnRows(pgxmock.NewRows(workspaceListColumns)).Times(1)

			_, _, err := i.List(t.Context(), workspaces.ListParams{Limit: 20, Deleted: new(deleted)})
			require.NoError(t, err, deleted)
		}
	})

	t.Run("db error", func(t *testing.T) {
		mocks.read.ExpectQuery("-- name: SelectWorkspaces").
			WithArgs(int32(20), int32(0), pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}).
			WillReturnError(assert.AnError)

		res, count, err := i.List(t.Context(), workspaces.ListParams{Limit: 20})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Empty(t, res)
		assert.Equal(t, int64(0), count)
	})
}
