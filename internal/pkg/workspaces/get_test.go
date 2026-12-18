package workspaces_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_GetBySlug(t *testing.T) {
	i, mocks := getInstance(t)

	t.Run("happy path", func(t *testing.T) {
		testhelpers.ExpectCacheGetWorkspaceBySlug(t, mocks.store, mocks.read, "test-slug")

		ws, err := i.GetBySlug(t.Context(), "test-slug")
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, "test-slug", ws.Slug())
	})

	t.Run("no such workspace", func(t *testing.T) {
		testhelpers.ExpectCacheGetWorkspaceBySlug(t, mocks.store, mocks.read, "test-slug", true)

		ws, err := i.GetBySlug(t.Context(), "test-slug")
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
		require.Nil(t, ws)
	})

	t.Run("db error", func(t *testing.T) {
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("workspace:slug:%s", "test-slug"),
			mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(assert.AnError).
			Once()

		ws, err := i.GetBySlug(t.Context(), "test-slug")
		require.ErrorIs(t, err, db.ErrDB)
		require.Nil(t, ws)
	})
}

func Test_Instance_GetByID(t *testing.T) {
	i, mocks := getInstance(t)
	id := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		testhelpers.ExpectCacheGetWorkspace(t, mocks.store, mocks.read, id)

		ws, err := i.Get(t.Context(), id)
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, "test-slug", ws.Slug())
	})

	t.Run("no such workspace", func(t *testing.T) {
		testhelpers.ExpectCacheGetWorkspace(t, mocks.store, mocks.read, id, true)

		ws, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
		require.Nil(t, ws)
	})

	t.Run("db error", func(t *testing.T) {
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("workspace:id:%s", id.String()),
			mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(assert.AnError).
			Once()

		ws, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, db.ErrDB)
		require.Nil(t, ws)
	})
}

func Test_Instance_Count(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: CountWorkspaces").
			WillReturnRows(m.read.NewRows([]string{"count"}).AddRow(int64(3)))

		count, err := i.Count(t.Context())
		require.NoError(t, err)
		assert.Equal(t, int64(3), count)
	})

	t.Run("zero workspaces", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: CountWorkspaces").
			WillReturnRows(m.read.NewRows([]string{"count"}).AddRow(int64(0)))

		count, err := i.Count(t.Context())
		require.NoError(t, err)
		assert.Equal(t, int64(0), count)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: CountWorkspaces").
			WillReturnError(assert.AnError)

		count, err := i.Count(t.Context())
		require.ErrorIs(t, err, db.ErrDB)
		assert.Equal(t, int64(0), count)
	})
}

func Test_Instance_Get_keepsState(t *testing.T) {
	i, mocks := getInstance(t)
	id := types.NewIDV7Random()
	row := &repository.SelectWorkspaceByIDRow{ID: id, Slug: "read-only", State: repository.WorkspaceStateReadOnly}
	cached := func(key string) {
		mocks.store.On("Once", mock.Anything, key,
			mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
			Run(func(args mock.Arguments) {
				switch dest := args.Get(2).(type) {
				case **repository.SelectWorkspaceByIDRow:
					*dest = row
				case **repository.SelectWorkspaceBySlugRow:
					*dest = (*repository.SelectWorkspaceBySlugRow)(row)
				}
			}).
			Return(nil).
			Once()
	}

	cached(fmt.Sprintf("workspace:id:%s", id.String()))
	ws, err := i.Get(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, repository.WorkspaceStateReadOnly, ws.State())

	cached("workspace:slug:read-only")
	ws, err = i.GetBySlug(t.Context(), "read-only")
	require.NoError(t, err)
	assert.Equal(t, repository.WorkspaceStateReadOnly, ws.State())
}
