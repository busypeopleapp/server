package projectgroups_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projectgroups"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	resourcesMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/projectgroups"
)

func getInstance(t testing.TB) (*projectgroups.Resources, *resourcesMocks.Projects) {
	t.Helper()
	m := resourcesMocks.NewProjects(t)
	return projectgroups.New(m, zap.NewNop()), m
}

// group returns a group of `ws` the caller sees with `role`; a group admin
// may manage it.
func group(id, ws types.IDV7, role projectsPkg.GroupRole) projectsPkg.ProjectGroup {
	return projectsPkg.ProjectGroup{
		ID: id, Workspace: ws, Name: "Design", Slug: "design",
		MembersCount: 3, AdminsCount: 1, ProjectsCount: 1,
		MyRole: role, CanManage: role == projectsPkg.GroupRoleAdmin,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
}

// expectGetGroup expects the read of the group by `user`.
func expectGetGroup(m *resourcesMocks.Projects, user types.IDV7, g projectsPkg.ProjectGroup) {
	m.On("GetGroup", mock.Anything, g.ID, mock.MatchedBy(func(a projectsPkg.Actor) bool {
		return a.User == user
	})).Return(g, nil).Once()
}

// newProject returns a project mock of the group with every getter of its
// output.
func newProject(t testing.TB, id, ws, group types.IDV7) *projectsMocks.Project {
	t.Helper()
	p := projectsMocks.NewProject(t)
	p.On("ID").Return(id).Maybe()
	p.On("Name").Return("Website").Maybe()
	p.On("Slug").Return("website").Maybe()
	p.On("Workspace").Return(ws).Maybe()
	p.On("Description").Return("").Maybe()
	p.On("LucideIcon").Return("").Maybe()
	p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
	p.On("Group").Return(new(group)).Maybe()
	p.On("Private").Return(false).Maybe()
	p.On("MilestonesEnabled").Return(false).Maybe()
	p.On("StatusesFromGroup").Return(false).Maybe()
	p.On("MemberCount").Return(int64(2)).Maybe()
	p.On("AdminCount").Return(int64(1)).Maybe()
	p.On("OpenedTasksCount").Return(int64(0)).Maybe()
	p.On("CreatedAt").Return(time.Now()).Maybe()
	p.On("UpdatedAt").Return(time.Now()).Maybe()
	p.On("Sprints").Return(projectsPkg.SprintSettings{}).Maybe()
	return p
}
