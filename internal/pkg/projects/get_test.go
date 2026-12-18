package projects_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Get(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)

		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

		p, err := i.Get(t.Context(), pDB.ID)
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, pDB.ID, p.ID())
		assert.Equal(t, "Test Project", p.Name())
		assert.Equal(t, pDB.Workspace, p.Workspace())
	})

	t.Run("no such project", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()

		testhelpers.ExpectCacheGetProject(t, m.store, m.read, id, true)

		p, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
		require.Nil(t, p)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()

		m.store.On("Once", mock.Anything, fmt.Sprintf("project:id:%s", id.String()),
			mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(assert.AnError).
			Once()

		p, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, db.ErrDB)
		require.Nil(t, p)
	})
}
