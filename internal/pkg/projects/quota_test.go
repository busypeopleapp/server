package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// Quota enforcement is exercised end-to-end in create_test.go (the
// quota-reached and under-limit subtests). These cases focus on the
// short-circuiting paths inside checkProjectsQuota that don't perform
// a count query.

func Test_Instance_CheckQuota_NoQuotaAssigned(t *testing.T) {
	i, m := getInstance(t)
	wsID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	w := wsMock.NewWorkspace(t)
	w.On("Plan").Return(types.NullIDV7{}).Maybe()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(w, nil).Once()

	m.write.ExpectBegin()
	expectProjectSlugPick(m, wsID, "plan")
	m.write.ExpectQuery("-- name: InsertProject").
		WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
		WillReturnRows(m.write.NewRows(
			[]string{
				"id",
				"name",
				"description",
				"workspace",
				"created_at",
				"updated_at",
				"lucide_icon",
				"private",
				"slug",
				"milestones_enabled",
				"sprints_enabled",
				"sprint_start_day",
				"sprint_length_days",
				"sprint_begin_date",
				"current_sprint", "archived_at", "project_group", "statuses_from_group",
			},
		).AddRow(pid, "Plan", pgtype.Text{}, wsID, time.Now().UTC(), time.Now().UTC(), pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false))
	expectBrokerProjectCreated(t, m, pid, wsID)
	expectAdminLogProjectCreated(t, m, pid, nil)
	expectDefaultTaskStatusSeeds(t, m, pid)
	m.write.ExpectCommit()

	_, err := i.Create(t.Context(), projects.CreateParams{Name: "Plan", Workspace: wsID})
	require.NoError(t, err)
}

func Test_Instance_CheckQuota_DanglingQuotaTreatedAsNoLimit(t *testing.T) {
	// A workspace assigned to a quota that has since been deleted should
	// not block project creation — the package treats `ErrNoSuchQuota` as
	// "no limit" rather than failing the create.
	i, m := getInstance(t)
	wsID := types.NewIDV7Random()
	planID := types.NewIDV7Random()
	pid := types.NewIDV7Random()

	w := wsMock.NewWorkspace(t)
	w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Maybe()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(w, nil).Once()
	m.plans.On("Get", mock.Anything, planID, mock.Anything).
		Return(nil, plans.ErrNoSuchPlan).Once()

	m.write.ExpectBegin()
	expectProjectSlugPick(m, wsID, "plan")
	m.write.ExpectQuery("-- name: InsertProject").
		WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
		WillReturnRows(m.write.NewRows(
			[]string{
				"id",
				"name",
				"description",
				"workspace",
				"created_at",
				"updated_at",
				"lucide_icon",
				"private",
				"slug",
				"milestones_enabled",
				"sprints_enabled",
				"sprint_start_day",
				"sprint_length_days",
				"sprint_begin_date",
				"current_sprint", "archived_at", "project_group", "statuses_from_group",
			},
		).AddRow(pid, "Plan", pgtype.Text{}, wsID, time.Now().UTC(), time.Now().UTC(), pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false))
	expectBrokerProjectCreated(t, m, pid, wsID)
	expectAdminLogProjectCreated(t, m, pid, nil)
	expectDefaultTaskStatusSeeds(t, m, pid)
	m.write.ExpectCommit()

	p, err := i.Create(t.Context(), projects.CreateParams{Name: "Plan", Workspace: wsID})
	require.NoError(t, err)
	assert.NotNil(t, p)
}

func Test_Instance_CheckQuota_PropagatesQuotaLookupError(t *testing.T) {
	i, m := getInstance(t)
	wsID := types.NewIDV7Random()
	planID := types.NewIDV7Random()

	w := wsMock.NewWorkspace(t)
	w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Maybe()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(w, nil).Once()
	m.plans.On("Get", mock.Anything, planID, mock.Anything).
		Return(nil, assert.AnError).Once()

	m.write.ExpectBegin()
	m.write.ExpectRollback()

	_, err := i.Create(t.Context(), projects.CreateParams{Name: "Plan", Workspace: wsID})
	require.ErrorIs(t, err, assert.AnError)
}
