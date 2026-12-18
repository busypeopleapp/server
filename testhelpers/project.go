package testhelpers

import (
	"fmt"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

// ProjectColumns lists the column names returned by the projects
// sqlc queries that scan into `repository.Project` (`RETURNING *`
// from InsertProject / UpdateProject, the `users_projects`-cascade
// SELECT in DeleteProject). Tests use this constant in
// `pgxmock.NewRows(...)` so a future migration that adds or reorders
// columns only requires updating one place.
var ProjectColumns = []string{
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
	"current_sprint",
	"archived_at",
	"project_group",
	"statuses_from_group",
}

// ProjectByIDRowColumns lists the columns returned by `SelectProjectByID`
// — the embedded `Project` row followed by the per-project member,
// admin and opened-tasks counts. Tests that exercise the Get path or
// the pre-delete Select use this list.
var ProjectByIDRowColumns = append(append([]string{}, ProjectColumns...),
	"member_count", "admin_count", "opened_tasks_count")

// GetTestDBProject returns a db test project for use in tests. When called
// with no arguments, the project carries the same workspace id as the
// fixture returned by [GetTestDBWorkspace] so cross-resource fixtures align
// out of the box.
func GetTestDBProject(t testing.TB, idAndWorkspace ...types.IDV7) *repository.Project {
	t.Helper()

	var pid, wsid types.IDV7
	switch {
	case len(idAndWorkspace) >= 2:
		pid = idAndWorkspace[0]
		wsid = idAndWorkspace[1]
	case len(idAndWorkspace) == 1:
		pid = idAndWorkspace[0]
		wsid = GetTestDBWorkspace(t).ID
	default:
		var err error
		pid, err = types.NewIDV7("01902c8a-0000-7000-8000-000000000001")
		require.NoError(t, err)
		wsid = GetTestDBWorkspace(t).ID
	}

	now := time.Now().UTC()
	return &repository.Project{
		ID:            pid,
		Name:          "Test Project",
		Slug:          "test-project",
		Workspace:     wsid,
		CreatedAt:     now,
		UpdatedAt:     now,
		CurrentSprint: 1,
	}
}

// ExpectCacheGetProject sets up the cache.Once expectation for project
// lookup by ID and the corresponding `SelectProjectByID` DB read mock.
// When `notFound` is true (and any value), the cache.Once call returns
// db.ErrNoRows and no DB query is staged — the SUT should map this to
// `ErrNoSuchProject`.
func ExpectCacheGetProject(
	t testing.TB,
	store *cachestoreMock.Storer,
	readMock pgxmock.PgxConnIface,
	id types.IDV7,
	notFound ...bool,
) {
	t.Helper()

	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("project:id:%s", id.String()),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)

	if len(notFound) > 0 && notFound[0] {
		exp.Return(db.ErrNoRows).Once()
		return
	}
	expectCacheProjectRow(t, exp, readMock, GetTestDBProject(t, id))
}

// ExpectCacheGetProjectRow is [ExpectCacheGetProject] serving the given
// project row, for a project with settings of its own (a group...).
func ExpectCacheGetProjectRow(
	t testing.TB,
	store *cachestoreMock.Storer,
	readMock pgxmock.PgxConnIface,
	pDB *repository.Project,
) {
	t.Helper()
	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("project:id:%s", pDB.ID.String()),
		mock.Anything,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)
	expectCacheProjectRow(t, exp, readMock, pDB)
}

// expectCacheProjectRow stages the read of the project row behind a
// cache.Once expectation.
func expectCacheProjectRow(t testing.TB, exp *mock.Call, readMock pgxmock.PgxConnIface, pDB *repository.Project) {
	t.Helper()
	id := pDB.ID
	readMock.ExpectQuery("-- name: SelectProjectByID").
		WithArgs(id).
		WillReturnRows(pgxmock.NewRows(ProjectByIDRowColumns).
			AddRow(
				pDB.ID, pDB.Name, pDB.Description, pDB.Workspace, pDB.CreatedAt, pDB.UpdatedAt, pDB.LucideIcon, pDB.Private, pDB.Slug, pDB.MilestonesEnabled,
				pDB.SprintsEnabled, pDB.SprintStartDay, pDB.SprintLengthDays, pDB.SprintBeginDate, pDB.CurrentSprint, pDB.ArchivedAt, pDB.ProjectGroup,
				pDB.StatusesFromGroup,
				int64(0), int64(0), int64(0), // member_count, admin_count, opened_tasks_count
			),
		).Times(1)

	exp.Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.(*repository.SelectProjectByIDRow)
		require.True(t, ok)
		dest, _ := args.Get(2).(**repository.SelectProjectByIDRow)
		*dest = got
	}).Once()
}
