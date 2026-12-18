package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleMove(t *testing.T) {
	wsID, user, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	area, areaTarget, team := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := func(pid types.IDV7, dryRun bool) projects.MoveInput {
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		return projects.MoveInput{
			ID: pid, Group: &group, DryRun: dryRun,
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, user),
		}
	}
	preview := &projectsPkg.MovePreview{
		MembersGained: []projectsPkg.ProjectMember{
			{UserID: types.NewIDV7Random(), Email: "b@example.com", IsAdmin: true},
		},
		MembersLost:    []projectsPkg.ProjectMember{{UserID: types.NewIDV7Random(), FirstName: "Ann"}},
		SelfLosesAdmin: true,
		Categories: []labels.CategoryMove{
			{Category: labels.Category{ID: area, Name: "area"}, Target: &labels.Category{ID: areaTarget}, Tasks: 3},
			{Category: labels.Category{ID: team, Name: "team"}, Boards: 1},
		},
	}

	t.Run("a dry run returns the project as it is and what the move would change", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		m.projects.On("MoveToGroup", mock.Anything, pid, mock.MatchedBy(func(p projectsPkg.MoveParams) bool {
			return p.DryRun && p.Group != nil && *p.Group == group && p.Actor.User == user
		}), mock.Anything).Return(preview, nil).Once()

		m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).Return(false, nil).Once()
		resp, err := r.HandleMove(t.Context(), input(pid, true))
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MoveOutput)
		require.True(t, ok)
		assert.Equal(t, pid, out.Project.ID)
		require.Len(t, out.MembersGained, 1)
		assert.True(t, out.MembersGained[0].IsAdmin)
		assert.Equal(t, "b@example.com", out.MembersGained[0].Email)
		require.Len(t, out.MembersLost, 1)
		assert.Equal(t, "Ann", out.MembersLost[0].FirstName)
		assert.NotNil(t, out.AdminsGained, "lists are never null")
		assert.Empty(t, out.AdminsLost)
		assert.True(t, out.SelfLosesAdmin)
		assert.False(t, out.SelfLosesAccess)
		assert.Equal(t, []projects.MovedCategoryOutput{
			{ID: area, Name: "area", Action: "matched", Target: &areaTarget, Tasks: 3},
			{ID: team, Name: "team", Action: "copied", Boards: 1},
		}, out.Categories)
		assert.NotNil(t, out.Conflicts, "lists are never null")
	})

	t.Run("a move returns the moved project, read again", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		m.projects.On("MoveToGroup", mock.Anything, pid, mock.MatchedBy(func(p projectsPkg.MoveParams) bool {
			return !p.DryRun
		}), mock.Anything).Return(&projectsPkg.MovePreview{}, nil).Once()
		moved := inGroup(newProjectMock(t, pid, wsID), group)
		m.projects.On("Get", mock.Anything, pid).Return(moved, nil).Once()
		expectGroupRefs(m, projectsPkg.GroupRef{ID: group, Name: "Design", Visible: true})
		m.projects.On("CanManageGroup", mock.Anything, group, mock.Anything).Return(true, nil).Once()

		m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Once()
		resp, err := r.HandleMove(t.Context(), input(pid, false))
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MoveOutput)
		require.True(t, ok)
		require.NotNil(t, out.Project.ProjectGroup)
		assert.Equal(t, group, out.Project.ProjectGroup.ID)
		require.NotNil(t, out.Project.CanRemoveFromGroup)
		assert.True(t, *out.Project.CanRemoveFromGroup)
		require.NotNil(t, out.Project.CanSwitchStatuses)
		assert.True(t, *out.Project.CanSwitchStatuses)
	})

	t.Run("label conflicts answer 409, listing them", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		m.projects.On("MoveToGroup", mock.Anything, pid, mock.Anything, mock.Anything).
			Return(nil, &projectsPkg.MoveConflictsError{Conflicts: []labels.Conflict{
				{Code: labels.ConflictValueMissing, Names: []string{"area::back"}},
			}}).Once()

		_, err := r.HandleMove(t.Context(), input(pid, false))
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.ProjectMoveConflicts, restErr.Type)
		require.NotNil(t, restErr.Data)
		assert.Equal(t, []resterrors.ErrorConflictData{
			{Code: labels.ConflictValueMissing, Names: []string{"area::back"}},
		}, restErr.Data.Conflicts)
	})

	t.Run("refusals", func(t *testing.T) {
		for domainErr, kind := range map[error]resterrors.ErrorType{
			projectsPkg.ErrNotGroupAdmin:   resterrors.Forbidden,
			projectsPkg.ErrNotProjectAdmin: resterrors.Forbidden,
			projectsPkg.ErrNoSuchGroup:     resterrors.NotFound,
			projectsPkg.ErrProjectArchived: resterrors.ProjectArchived,
		} {
			r, m := getInstance(t)
			pid := types.NewIDV7Random()
			m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
			m.projects.On("MoveToGroup", mock.Anything, pid, mock.Anything, mock.Anything).Return(nil, domainErr).Once()

			_, err := r.HandleMove(t.Context(), input(pid, false))
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr, domainErr.Error())
			assert.Equal(t, kind, restErr.Type, domainErr.Error())
		}
	})
}
