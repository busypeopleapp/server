package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleSwitchStatuses(t *testing.T) {
	wsID, user, board := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := func(pid types.IDV7, inherit, dryRun bool) projects.SwitchStatusesInput {
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		return projects.SwitchStatusesInput{
			ID: pid, Inherit: &inherit, DryRun: dryRun,
			WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, user),
		}
	}

	t.Run("a dry run returns the project as it is and what the switch would do", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		m.projects.On("SwitchStatusesInheritance", mock.Anything, pid,
			mock.MatchedBy(func(p projectsPkg.SwitchStatusesParams) bool {
				return p.DryRun && p.Inherit && p.Actor.User == user
			}), mock.Anything).
			Return(&projectsPkg.StatusesChange{
				Kind: projectsPkg.StatusesReplaced, Removed: []string{"Doing"}, TasksReset: 2,
				BoardsReset: []projectsPkg.BoardRef{{ID: board, Name: "Kanban"}},
			}, nil).Once()
		m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Once()

		resp, err := r.HandleSwitchStatuses(t.Context(), input(pid, true, true))
		require.NoError(t, err)
		out, ok := resp.Response.(projects.SwitchStatusesOutput)
		require.True(t, ok)
		assert.Equal(t, pid, out.Project.ID)
		assert.Equal(t, &projects.StatusesChangeOutput{
			Kind: "replaced", Removed: []string{"Doing"}, TasksReset: 2,
			BoardsReset: []projects.BoardRefOutput{{ID: board, Name: "Kanban"}},
		}, out.Statuses)
	})

	t.Run("a switch returns the project read again", func(t *testing.T) {
		r, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Twice()
		m.projects.On("SwitchStatusesInheritance", mock.Anything, pid,
			mock.MatchedBy(func(p projectsPkg.SwitchStatusesParams) bool { return !p.DryRun && !p.Inherit }),
			mock.Anything).
			Return(&projectsPkg.StatusesChange{Kind: projectsPkg.StatusesCopied}, nil).Once()
		m.projects.On("CanSwitchStatuses", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Once()

		resp, err := r.HandleSwitchStatuses(t.Context(), input(pid, false, false))
		require.NoError(t, err)
		out, ok := resp.Response.(projects.SwitchStatusesOutput)
		require.True(t, ok)
		require.NotNil(t, out.Statuses)
		assert.Equal(t, "copied", out.Statuses.Kind)
		assert.NotNil(t, out.Statuses.Removed, "lists are never null")
		assert.NotNil(t, out.Statuses.BoardsReset, "lists are never null")
	})

	t.Run("refusals", func(t *testing.T) {
		for domainErr, kind := range map[error]resterrors.ErrorType{
			projectsPkg.ErrNotGroupAdmin:     resterrors.Forbidden,
			projectsPkg.ErrNotProjectAdmin:   resterrors.Forbidden,
			projectsPkg.ErrProjectNotInGroup: resterrors.ProjectNotInGroup,
			projectsPkg.ErrProjectArchived:   resterrors.ProjectArchived,
		} {
			r, m := getInstance(t)
			pid := types.NewIDV7Random()
			m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
			m.projects.On("SwitchStatusesInheritance", mock.Anything, pid, mock.Anything, mock.Anything).
				Return(nil, domainErr).Once()

			_, err := r.HandleSwitchStatuses(t.Context(), input(pid, true, false))
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr, domainErr.Error())
			assert.Equal(t, kind, restErr.Type, domainErr.Error())
		}
	})
}
