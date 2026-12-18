package projects_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	resourcesMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/projects"
)

type mocks struct {
	documents *resourcesMocks.Documents
	projects  *resourcesMocks.Projects
	write     pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*projects.Resources, *mocks) {
	t.Helper()

	dbDriver, _, write := testhelpers.GetTestDB(t)
	m := mocks{
		documents: resourcesMocks.NewDocuments(t),
		projects:  resourcesMocks.NewProjects(t),
		write:     write,
	}

	t.Cleanup(func() {
		m.documents.AssertExpectations(t)
		m.projects.AssertExpectations(t)
	})

	r := projects.New(m.projects, m.documents, testhelpers.GetTestApps(t), dbDriver, zap.NewNop())

	// A task's family is the task as given, unless a test says otherwise.
	m.projects.On("TaskFamily", mock.Anything, mock.Anything).Return(
		func(_ context.Context, t projectsPkg.Task, _ ...pgx.Tx) (projectsPkg.Task, *projectsPkg.TaskParent, error) {
			return t, nil, nil
		}).Maybe()
	// Projects are in no group, unless a test says otherwise.
	m.projects.On("GroupRefs", mock.Anything, mock.Anything, mock.Anything).
		Return(map[types.IDV7]projectsPkg.GroupRef{}, nil).Maybe()
	return r, &m
}

// newProjectMock builds a `projects.Project` mock that exposes the
// scalar getters (ID/Name/Workspace/CreatedAt/UpdatedAt/LucideIcon
// /MemberCount/AdminCount) with `.Maybe()` so individual subtests
// don't have to repeat the wiring. IsAdmin / IsMember expectations
// remain test-specific and are set explicitly when needed. Member /
// admin counts default to 0; tests that need a specific count should
// override before consuming the mock. Milestones are enabled unless
// `milestones` is false; sprints are disabled (see newSprintProjectMock).
func newProjectMock(t testing.TB, pid, wsID types.IDV7, milestones ...bool) *projectsMocks.Project {
	t.Helper()
	return buildProjectMock(t, pid, wsID, len(milestones) == 0 || milestones[0], projectsPkg.SprintSettings{Current: 1})
}

// newSprintProjectMock is newProjectMock with the given sprint settings.
func newSprintProjectMock(
	t testing.TB,
	pid, wsID types.IDV7,
	sprints projectsPkg.SprintSettings,
) *projectsMocks.Project {
	t.Helper()
	return buildProjectMock(t, pid, wsID, true, sprints)
}

func buildProjectMock(
	t testing.TB,
	pid, wsID types.IDV7,
	milestones bool,
	sprints projectsPkg.SprintSettings,
) *projectsMocks.Project {
	t.Helper()
	p := projectsMocks.NewProject(t)
	p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
	p.On("Group").Return((*types.IDV7)(nil)).Maybe()
	p.On("ID").Return(pid).Maybe()
	p.On("Name").Return("Test Project").Maybe()
	p.On("Slug").Return("test-project").Maybe()
	p.On("Workspace").Return(wsID).Maybe()
	p.On("LucideIcon").Return("").Maybe()
	p.On("Description").Return("").Maybe()
	p.On("MemberCount").Return(int64(0)).Maybe()
	p.On("AdminCount").Return(int64(0)).Maybe()
	p.On("OpenedTasksCount").Return(int64(0)).Maybe()
	p.On("Private").Return(false).Maybe()
	p.On("MilestonesEnabled").Return(milestones).Maybe()
	p.On("StatusesFromGroup").Return(false).Maybe()
	p.On("Sprints").Return(sprints).Maybe()
	now := time.Now().UTC()
	p.On("CreatedAt").Return(now).Maybe()
	p.On("UpdatedAt").Return(now).Maybe()
	return p
}

// expectDescription stages the transaction of a task or milestone
// creation and its description document; it returns the document's id.
// The caller stages the commit, or the rollback of a failure.
func expectDescription(m *mocks, project types.IDV7, profile docsModule.Profile) types.IDV7 {
	id := types.NewIDV7Random()
	m.write.ExpectBegin()
	m.documents.On("CreateDescription", mock.Anything, project, profile, mock.Anything, mock.Anything).
		Return(docsModule.Document{ID: id, Profile: profile}, nil).Once()
	return id
}
