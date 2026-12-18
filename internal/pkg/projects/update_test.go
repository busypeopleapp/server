package projects_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Update(t *testing.T) {
	t.Run("happy path rename", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		wsID := types.NewIDV7Random()
		newName := "Renamed"
		now := time.Now().UTC()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateProject").
			WithArgs(pid, db.FromString(newName), pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, newName, pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectUpdated(t, m, pid, wsID)
		expectAdminLogProjectUpdated(t, m, pid, nil)
		m.write.ExpectCommit()

		// Cache invalidation, then re-fetch via Get → routes through the
		// read connection (Update committed its own tx before Get is called).
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pid.String())).
			Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pid)

		p, err := i.Update(t.Context(), pid, projects.UpdateParams{Name: &newName})
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, pid, p.ID())
	})

	t.Run("name conflict surfaces ErrUsedName", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		newName := "Renamed"

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateProject").
			WithArgs(pid, db.FromString(newName), pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		p, err := i.Update(t.Context(), pid, projects.UpdateParams{Name: &newName})
		require.ErrorIs(t, err, projects.ErrUsedName)
		require.Nil(t, p)
	})

	t.Run("toggle private flag forwards the pgtype.Bool", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		wsID := types.NewIDV7Random()
		now := time.Now().UTC()
		makePrivate := true

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateProject").
			WithArgs(pid, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, db.FromBool(true), pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, true, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectUpdated(t, m, pid, wsID)
		expectAdminLogProjectUpdated(t, m, pid, nil)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pid.String())).
			Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pid)

		_, err := i.Update(t.Context(), pid, projects.UpdateParams{Private: &makePrivate})
		require.NoError(t, err)
	})

	t.Run("update with no changes still publishes and logs", func(t *testing.T) {
		// UpdateParams.Name == nil → SQL COALESCE keeps the existing name,
		// but we still emit ProjectUpdated and an admin log entry, then
		// invalidate the cache. This mirrors workspaces.Update semantics.
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		wsID := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateProject").
			WithArgs(pid, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectUpdated(t, m, pid, wsID)
		expectAdminLogProjectUpdated(t, m, pid, nil)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pid.String())).
			Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pid)

		_, err := i.Update(t.Context(), pid, projects.UpdateParams{})
		require.NoError(t, err)
	})
}

func expectBrokerProjectUpdated(t testing.TB, m mocks, pid, wsID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		mock.Anything,
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.ProjectUpdated) bool {
			return msg.ProjectID == pid && msg.WorkspaceID == wsID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogProjectUpdated(t testing.TB, m mocks, pid types.IDV7, actor *types.IDV7) {
	t.Helper()
	m.adminLogs.On("Create",
		mock.Anything,
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionUpdate ||
				p.SubjectType != repository.AdminLogSubjectTypeProject ||
				p.SubjectID != pid.String() {
				return false
			}
			if actor == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *actor
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}
