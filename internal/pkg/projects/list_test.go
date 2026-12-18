package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_List(t *testing.T) {
	wsID := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("happy path no filter", func(t *testing.T) {
		i, m := getInstance(t)
		pid1, pid2 := types.NewIDV7Random(), types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectProjects").
			WithArgs(wsID, int32(20), int32(0), pgtype.Text{}, db.FromBool(false), types.NullIDV7{}, types.NullIDV7{}, pgtype.Bool{}, "").
			WillReturnRows(
				m.read.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count", "full_count"}).
					AddRow(pid1, "alpha", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false, int64(2), int64(0), int64(3), int64(2)).
					AddRow(pid2, "beta", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false, int64(0), int64(0), int64(0), int64(2)),
			)

		list, total, err := i.List(t.Context(), projects.ListParams{
			Workspace: wsID,
			Limit:     20,
			Offset:    0,
		})
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, int64(2), total)
		assert.Equal(t, "alpha", list[0].Name())
		assert.Equal(t, "beta", list[1].Name())
	})

	t.Run("happy path with name filter", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		filter := "alph"

		m.read.ExpectQuery("-- name: SelectProjects").
			WithArgs(wsID, int32(20), int32(0), db.FromString(filter), db.FromBool(false), types.NullIDV7{}, types.NullIDV7{}, pgtype.Bool{}, "").
			WillReturnRows(
				m.read.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count", "full_count"}).
					AddRow(pid, "alpha", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false, int64(1), int64(1), int64(0), int64(1)),
			)

		list, total, err := i.List(t.Context(), projects.ListParams{
			Workspace: wsID,
			Name:      &filter,
			Limit:     20,
			Offset:    0,
		})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, int64(1), total)
	})

	t.Run("empty result", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectProjects").
			WithArgs(wsID, int32(20), int32(0), pgtype.Text{}, db.FromBool(false), types.NullIDV7{}, types.NullIDV7{}, pgtype.Bool{}, "").
			WillReturnRows(pgxmock.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count", "full_count"}))

		list, total, err := i.List(t.Context(), projects.ListParams{
			Workspace: wsID,
			Limit:     20,
		})
		require.NoError(t, err)
		assert.Empty(t, list)
		assert.Equal(t, int64(0), total)
	})

	t.Run("workspace admin bypasses the private filter", func(t *testing.T) {
		// `CallerIsWorkspaceAdmin = true` short-circuits the visibility
		// clause in SQL; the domain just forwards `db.FromBool(true)` and
		// the caller id as a populated NullIDV7.
		i, m := getInstance(t)
		caller := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectProjects").
			WithArgs(wsID, int32(20), int32(0), pgtype.Text{}, db.FromBool(true), types.NewNullIDV7FromIDV7(&caller), types.NullIDV7{}, pgtype.Bool{}, "").
			WillReturnRows(pgxmock.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count", "full_count"}))

		_, _, err := i.List(t.Context(), projects.ListParams{
			Workspace:              wsID,
			Limit:                  20,
			Caller:                 caller,
			CallerIsWorkspaceAdmin: true,
		})
		require.NoError(t, err)
	})

	t.Run("non-admin caller forwards caller for the visibility filter", func(t *testing.T) {
		// A non-admin caller is matched against `users_projects` in SQL.
		// The domain layer's job is just to forward the id and the bool.
		i, m := getInstance(t)
		caller := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectProjects").
			WithArgs(wsID, int32(20), int32(0), pgtype.Text{}, db.FromBool(false), types.NewNullIDV7FromIDV7(&caller), types.NullIDV7{}, pgtype.Bool{}, "").
			WillReturnRows(pgxmock.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count", "full_count"}))

		_, _, err := i.List(t.Context(), projects.ListParams{
			Workspace: wsID,
			Limit:     20,
			Caller:    caller,
		})
		require.NoError(t, err)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectProjects").
			WithArgs(wsID, int32(20), int32(0), pgtype.Text{}, db.FromBool(false), types.NullIDV7{}, types.NullIDV7{}, pgtype.Bool{}, "").
			WillReturnError(assert.AnError)

		list, total, err := i.List(t.Context(), projects.ListParams{
			Workspace: wsID,
			Limit:     20,
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, list)
		assert.Equal(t, int64(0), total)
	})
}
