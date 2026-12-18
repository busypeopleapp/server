package projects_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

// expectCacheUserProjects stages a cache.Once mock for
// GetUserProjectsInWorkspace. When `returnErr` is set the cache short-
// circuits with that error and no fallback fn runs; otherwise the fn is
// invoked so the underlying pgxmock DB expectation is consumed.
func expectCacheUserProjects(
	t testing.TB,
	store *cachestoreMock.Storer,
	user, workspace types.IDV7,
	returnErr error,
) {
	t.Helper()

	var rows []*repository.SelectUserProjectsInWorkspaceRow
	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("user_projects:%s:%s", user.String(), workspace.String()),
		&rows,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)

	if returnErr != nil {
		exp.Return(returnErr).Once()
		return
	}

	exp.Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(context.Background())
		require.NoError(t, err)
		got, ok := v.([]*repository.SelectUserProjectsInWorkspaceRow)
		require.True(t, ok)
		dest := args.Get(2).(*[]*repository.SelectUserProjectsInWorkspaceRow)
		*dest = got
	}).Once()
}

func Test_Instance_GetUserProjectsInWorkspace(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		userID := types.NewIDV7Random()
		wsID := types.NewIDV7Random()
		pid1, pid2 := types.NewIDV7Random(), types.NewIDV7Random()
		now := time.Now().UTC()

		m.read.ExpectQuery("-- name: SelectUserProjectsInWorkspace").
			WithArgs(userID, wsID).
			WillReturnRows(
				m.read.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count"}).
					AddRow(pid1, "alpha", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false, int64(2), int64(1), int64(4)).
					AddRow(pid2, "beta", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false, int64(0), int64(0), int64(0)),
			)
		expectCacheUserProjects(t, m.store, userID, wsID, nil)

		list, err := i.GetUserProjectsInWorkspace(t.Context(), userID, wsID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, "alpha", list[0].Name())
		assert.Equal(t, "beta", list[1].Name())
	})

	t.Run("empty result", func(t *testing.T) {
		i, m := getInstance(t)
		userID := types.NewIDV7Random()
		wsID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectsInWorkspace").
			WithArgs(userID, wsID).
			WillReturnRows(pgxmock.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count"}))
		expectCacheUserProjects(t, m.store, userID, wsID, nil)

		list, err := i.GetUserProjectsInWorkspace(t.Context(), userID, wsID)
		require.NoError(t, err)
		assert.Empty(t, list)
	})

	t.Run("cache error", func(t *testing.T) {
		// A cache.Once failure short-circuits with db.ErrDB without ever
		// hitting the DB — pgxmock has nothing staged.
		i, m := getInstance(t)
		userID := types.NewIDV7Random()
		wsID := types.NewIDV7Random()

		expectCacheUserProjects(t, m.store, userID, wsID, assert.AnError)

		list, err := i.GetUserProjectsInWorkspace(t.Context(), userID, wsID)
		require.ErrorIs(t, err, db.ErrDB)
		require.Nil(t, list)
	})
}
