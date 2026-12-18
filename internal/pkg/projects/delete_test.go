package projects_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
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

func Test_Instance_Delete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		wsID := types.NewIDV7Random()
		actor := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		// SelectProjectByID returns the embedded project row plus the
		// member/admin counts; pre-delete we only consume the project
		// fields, so the counts are arbitrary placeholders.
		m.write.ExpectQuery("-- name: SelectProjectByID").
			WithArgs(pid).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group", "member_count", "admin_count", "opened_tasks_count"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false, int64(0), int64(0), int64(0)),
			)
		m.write.ExpectExec("-- name: DeleteProject").
			WithArgs(pid).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectBrokerProjectDeleted(t, m, pid, wsID)
		expectAdminLogProject(t, m, pid, repository.AdminLogActionDelete, &actor)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pid.String())).
			Return().Once()

		deleted := testhelpers.WatchMetric(t, "bp_projects_projects_deleted_total")
		err := i.Delete(t.Context(), pid, &actor)
		require.NoError(t, err)
		deleted(1)
	})

	t.Run("project does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectByID").
			WithArgs(pid).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		err := i.Delete(t.Context(), pid, nil)
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})
}

func expectBrokerProjectDeleted(t testing.TB, m mocks, pid, wsID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		mock.Anything,
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.ProjectDeleted) bool {
			return msg.ProjectID == pid && msg.WorkspaceID == wsID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogProject(
	t testing.TB,
	m mocks,
	pid types.IDV7,
	action repository.AdminLogAction,
	actor *types.IDV7,
) {
	t.Helper()
	m.adminLogs.On("Create",
		mock.Anything,
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != action ||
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
