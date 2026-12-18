package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// expectSlugsLike stages the lookup of the workspace slugs already taken
// for `base`.
func expectSlugsLike(m mocks, base string, taken ...string) {
	rows := m.read.NewRows([]string{"slug"})
	for _, t := range taken {
		rows.AddRow(t)
	}
	m.read.ExpectQuery("-- name: SelectWorkspaceSlugsLike").WithArgs(base).WillReturnRows(rows)
}

func Test_Instance_GenerateSlug(t *testing.T) {
	t.Run("base slug is free", func(t *testing.T) {
		i, mks := getInstance(t)
		expectSlugsLike(mks, "my-workspace")

		slug, err := i.GenerateSlug(t.Context(), "My Workspace")
		require.NoError(t, err)
		assert.Equal(t, "my-workspace", slug)
	})

	t.Run("takes the first free suffix", func(t *testing.T) {
		i, mks := getInstance(t)
		expectSlugsLike(mks, "my-workspace", "my-workspace", "my-workspace-2", "my-workspace-4")

		slug, err := i.GenerateSlug(t.Context(), "My Workspace")
		require.NoError(t, err)
		assert.Equal(t, "my-workspace-3", slug)
	})

	t.Run("a name without slug characters falls back to workspace", func(t *testing.T) {
		i, mks := getInstance(t)
		expectSlugsLike(mks, "workspace")

		slug, err := i.GenerateSlug(t.Context(), "🚀")
		require.NoError(t, err)
		assert.Equal(t, "workspace", slug)
	})

	t.Run("a reserved slug counts as taken", func(t *testing.T) {
		i, mks := getInstance(t)
		expectSlugsLike(mks, "admin")

		slug, err := i.GenerateSlug(t.Context(), "Admin")
		require.NoError(t, err)
		assert.Equal(t, "admin-2", slug)
	})

	t.Run("db error on lookup", func(t *testing.T) {
		i, mks := getInstance(t)
		mks.read.ExpectQuery("-- name: SelectWorkspaceSlugsLike").
			WithArgs("my-workspace").
			WillReturnError(assert.AnError)

		slug, err := i.GenerateSlug(t.Context(), "My Workspace")
		require.ErrorIs(t, err, db.ErrDB)
		assert.Empty(t, slug)
	})
}

func Test_Instance_CheckSlug(t *testing.T) {
	t.Run("invalid", func(t *testing.T) {
		i, _ := getInstance(t)
		err := i.CheckSlug(t.Context(), "Acme")
		require.ErrorIs(t, err, workspaces.ErrInvalidSlug)
		require.NotErrorIs(t, err, workspaces.ErrReservedSlug)
	})

	t.Run("reserved", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, slug := range workspaces.ReservedSlugs {
			err := i.CheckSlug(t.Context(), slug)
			require.ErrorIs(t, err, workspaces.ErrReservedSlug)
			require.ErrorIs(t, err, workspaces.ErrInvalidSlug)
		}
	})

	for name, taken := range map[string]bool{"free": false, "taken": true} {
		t.Run(name, func(t *testing.T) {
			i, mks := getInstance(t)
			mks.read.ExpectQuery("-- name: SelectWorkspaceSlugTaken").WithArgs("acme").
				WillReturnRows(mks.read.NewRows([]string{"exists"}).AddRow(taken))
			err := i.CheckSlug(t.Context(), "acme")
			if taken {
				require.ErrorIs(t, err, workspaces.ErrUsedSlug)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("the query fails", func(t *testing.T) {
		i, mks := getInstance(t)
		mks.read.ExpectQuery("-- name: SelectWorkspaceSlugTaken").WithArgs("acme").WillReturnError(assert.AnError)
		require.ErrorIs(t, i.CheckSlug(t.Context(), "acme"), db.ErrDB)
	})
}
