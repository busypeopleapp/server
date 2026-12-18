package projects_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// outsiderEnv wires a project of the workspace, public or private, and a
// caller who is a workspace member, neither in the project nor a
// workspace admin.
func outsiderEnv(
	t *testing.T, pid, wsID, user types.IDV7, private bool,
) (*projects.Resources, *mocks, wsPkg.Workspace) {
	t.Helper()
	r, m := getInstance(t)
	ws := testhelpers.GetTestWorkspace(t)
	ws.On("IsAdmin", mock.Anything, user).Return(false, nil).Maybe()
	p := projectsMocks.NewProject(t)
	p.On("ArchivedAt").Return((*time.Time)(nil)).Maybe()
	p.On("ID").Return(pid).Maybe()
	p.On("Workspace").Return(wsID).Maybe()
	p.On("Private").Return(private).Maybe()
	p.On("MilestonesEnabled").Return(true).Maybe()
	p.On("StatusesFromGroup").Return(false).Maybe()
	p.On("Sprints").Return(sprintSettings(3)).Maybe()
	p.On("IsMember", mock.Anything, user).Return(false, nil).Maybe()
	m.projects.On("Get", mock.Anything, pid).Return(p, nil)
	return r, m, ws
}

func Test_Resource_PublicProjectReads(t *testing.T) {
	wsID, pid, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a workspace member outside a public project reads its sprints, milestones and boards", func(t *testing.T) {
		r, m, ws := outsiderEnv(t, pid, wsID, me, false)
		user := testhelpers.GetTestUser(t, me)

		m.projects.On("ListSprints", mock.Anything, pid, mock.Anything).
			Return([]projectsPkg.Sprint{sprintSettings(3).Sprint(3)}, int64(1), nil).Once()
		sprints := projects.GetSprintsInput{ID: pid, WorkspaceID: wsID, Workspace: ws, User: user, Upcoming: 5}
		require.Nil(t, sprints.UnmarshalHeaders(t.Context()))
		_, err := r.HandleGetSprints(t.Context(), sprints)
		require.NoError(t, err)

		m.projects.On("ListMilestones", mock.Anything, pid, mock.Anything).
			Return([]projectsPkg.Milestone{{ID: types.NewIDV7Random(), Project: pid, Name: "v1"}}, nil).Once()
		_, err = r.HandleGetMilestones(t.Context(), projects.GetMilestonesInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: user,
		})
		require.NoError(t, err)

		m.projects.On("ListBoards", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListBoardsParams) bool {
			return p.Project == pid && p.Viewer == me
		}), mock.Anything).Return([]projectsPkg.Board{}, int64(0), nil).Once()
		boards := projects.GetBoardsInput{ID: pid, WorkspaceID: wsID, Workspace: ws, User: user}
		require.Nil(t, boards.UnmarshalHeaders(t.Context()))
		_, err = r.HandleGetBoards(t.Context(), boards)
		require.NoError(t, err)
	})

	t.Run("a private project is 404 to them", func(t *testing.T) {
		r, _, ws := outsiderEnv(t, pid, wsID, me, true)
		user := testhelpers.GetTestUser(t, me)

		sprints := projects.GetSprintsInput{ID: pid, WorkspaceID: wsID, Workspace: ws, User: user}
		require.Nil(t, sprints.UnmarshalHeaders(t.Context()))
		_, err := r.HandleGetSprints(t.Context(), sprints)
		requireRestError(t, err, resterrors.NotFound)

		_, err = r.HandleGetSprint(t.Context(), projects.GetSprintInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: user, Sprint: "current",
		})
		requireRestError(t, err, resterrors.NotFound)

		_, err = r.HandleGetMilestones(t.Context(), projects.GetMilestonesInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: user,
		})
		requireRestError(t, err, resterrors.NotFound)

		_, err = r.HandleGetMilestone(t.Context(), projects.GetMilestoneInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: user, MilestoneID: types.NewIDV7Random(),
		})
		requireRestError(t, err, resterrors.NotFound)

		boards := projects.GetBoardsInput{ID: pid, WorkspaceID: wsID, Workspace: ws, User: user}
		require.Nil(t, boards.UnmarshalHeaders(t.Context()))
		_, err = r.HandleGetBoards(t.Context(), boards)
		requireRestError(t, err, resterrors.NotFound)

		_, err = r.HandleGetBoard(t.Context(), projects.GetBoardInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: user, BoardID: types.NewIDV7Random(),
		})
		requireRestError(t, err, resterrors.NotFound)

		_, err = r.HandleGetBoardBySlug(t.Context(), projects.GetBoardBySlugInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: user, Slug: "mine",
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("outside the project, only shared boards and their own are readable", func(t *testing.T) {
		for name, tc := range map[string]struct {
			board projectsPkg.Board
			ok    bool
		}{
			"shared":            {projectsPkg.Board{Shared: true, Owner: types.NewNullIDV7FromIDV7(&other)}, true},
			"their own":         {projectsPkg.Board{Owner: types.NewNullIDV7FromIDV7(&me)}, true},
			"someone else's":    {projectsPkg.Board{Owner: types.NewNullIDV7FromIDV7(&other)}, false},
			"ownerless private": {projectsPkg.Board{}, false},
		} {
			r, m, ws := outsiderEnv(t, pid, wsID, me, false)
			b := tc.board
			b.ID, b.Project, b.Name, b.Slug = types.NewIDV7Random(), pid, "Board", "board"
			m.projects.On("GetBoard", mock.Anything, b.ID).Return(b, nil).Once()
			m.projects.On("GetBoardBySlug", mock.Anything, pid, "board").Return(b, nil).Once()

			_, err := r.HandleGetBoard(t.Context(), projects.GetBoardInput{
				ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, me), BoardID: b.ID,
			})
			_, slugErr := r.HandleGetBoardBySlug(t.Context(), projects.GetBoardBySlugInput{
				ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, me), Slug: "board",
			})
			if tc.ok {
				require.NoError(t, err, name)
				require.NoError(t, slugErr, name)
				continue
			}
			requireRestError(t, err, resterrors.NotFound)
			requireRestError(t, slugErr, resterrors.NotFound)
		}
	})

	t.Run("project members still read any board", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, boardCaller{id: me})
		b := projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid, Name: "Theirs", Slug: "theirs",
			Owner: types.NewNullIDV7FromIDV7(&other)}
		m.projects.On("GetBoard", mock.Anything, b.ID).Return(b, nil).Once()
		resp, err := r.HandleGetBoard(t.Context(), projects.GetBoardInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, me), BoardID: b.ID,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.BoardOutput)
		require.True(t, ok)
		assert.Equal(t, b.ID, out.ID)
	})
}
