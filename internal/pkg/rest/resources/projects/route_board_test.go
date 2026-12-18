package projects_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// boardCaller describes the caller of a board endpoint: a project
// member, optionally a project admin.
type boardCaller struct {
	id           types.IDV7
	projectAdmin bool
}

// boardEnv wires a project of the workspace and a caller who is a member
// of it (not a workspace admin), with the given project-admin role.
func boardEnv(t *testing.T, pid, wsID types.IDV7, c boardCaller) (*projects.Resources, *mocks, wsPkg.Workspace) {
	t.Helper()
	r, m := getInstance(t)
	ws := testhelpers.GetTestWorkspace(t)
	ws.On("IsAdmin", mock.Anything, c.id).Return(false, nil).Maybe()
	p := newProjectMock(t, pid, wsID)
	p.On("IsMember", mock.Anything, c.id).Return(true, nil).Maybe()
	p.On("IsAdmin", mock.Anything, c.id).Return(c.projectAdmin, nil).Maybe()
	m.projects.On("Get", mock.Anything, pid).Return(p, nil)
	return r, m, ws
}

func requireRestError(t *testing.T, err error, typ resterrors.ErrorType) {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, typ, restErr.Type)
}

func Test_Resource_HandlePostBoard(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}
	admin := boardCaller{id: types.NewIDV7Random(), projectAdmin: true}

	t.Run("a member creates a board they own", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, member)
		m.projects.On("CreateBoard", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CreateBoardParams) bool {
				return p.Project == pid && p.Owner == member.id && p.Name == "Mine" && !p.Shared
			}), mock.Anything,
		).Return(projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid, Name: "Mine"}, nil).Once()

		resp, err := r.HandlePostBoard(t.Context(), projects.PostBoardInput{
			ID: pid, Name: "Mine", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("include_todo defaults to true and an explicit false is kept", func(t *testing.T) {
		no := false
		for _, tc := range []struct {
			sent *bool
			want bool
		}{{nil, true}, {&no, false}} {
			r, m, ws := boardEnv(t, pid, wsID, member)
			m.projects.On("CreateBoard", mock.Anything,
				mock.MatchedBy(func(p projectsPkg.CreateBoardParams) bool { return p.IncludeTodo == tc.want }),
				mock.Anything,
			).Return(projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid, Name: "B"}, nil).Once()

			_, err := r.HandlePostBoard(t.Context(), projects.PostBoardInput{
				ID: pid, Name: "B", IncludeTodo: tc.sent, WorkspaceID: wsID, Workspace: ws,
				User: testhelpers.GetTestUser(t, member.id),
			})
			require.NoError(t, err)
		}
	})

	t.Run("a member cannot create a shared board", func(t *testing.T) {
		r, _, ws := boardEnv(t, pid, wsID, member)
		_, err := r.HandlePostBoard(t.Context(), projects.PostBoardInput{
			ID: pid, Name: "Team", Shared: true, WorkspaceID: wsID, Workspace: ws,
			User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an admin can create a shared board", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, admin)
		m.projects.On("CreateBoard", mock.Anything,
			mock.MatchedBy(func(p projectsPkg.CreateBoardParams) bool { return p.Shared }), mock.Anything,
		).Return(projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid, Name: "Team", Shared: true}, nil).Once()

		_, err := r.HandlePostBoard(t.Context(), projects.PostBoardInput{
			ID: pid, Name: "Team", Shared: true, WorkspaceID: wsID, Workspace: ws,
			User: testhelpers.GetTestUser(t, admin.id),
		})
		require.NoError(t, err)
	})

	t.Run("validation errors are 422", func(t *testing.T) {
		for _, domainErr := range []error{
			projectsPkg.ErrInvalidBoardName, projectsPkg.ErrInvalidBoardStatus, projectsPkg.ErrInvalidBoardAssignee,
		} {
			r, m, ws := boardEnv(t, pid, wsID, member)
			m.projects.On("CreateBoard", mock.Anything, mock.Anything, mock.Anything).
				Return(projectsPkg.Board{}, domainErr).Once()
			_, err := r.HandlePostBoard(t.Context(), projects.PostBoardInput{
				ID: pid, Name: "X", WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
			})
			requireRestError(t, err, resterrors.InvalidRequest)
		}
	})
}

func Test_Resource_HandleGetBoards(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}

	r, m, ws := boardEnv(t, pid, wsID, member)
	m.projects.On("ListBoards", mock.Anything,
		mock.MatchedBy(func(p projectsPkg.ListBoardsParams) bool {
			return p.Project == pid && p.Viewer == member.id
		}), mock.Anything,
	).Return([]projectsPkg.Board{{ID: types.NewIDV7Random(), Project: pid, Name: "B"}}, int64(1), nil).Once()

	resp, err := r.HandleGetBoards(t.Context(), projects.GetBoardsInput{
		ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
	})
	require.NoError(t, err)
	out, ok := resp.Response.(projects.BoardsOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
}

func Test_Resource_HandleGetBoard(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	member := boardCaller{id: types.NewIDV7Random()}
	someoneElse := types.NewIDV7Random()

	t.Run("any member reads another member's private board", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, member)
		bid := types.NewIDV7Random()
		m.projects.On("GetBoard", mock.Anything, bid, mock.Anything).Return(projectsPkg.Board{
			ID: bid, Project: pid, Owner: types.NewNullIDV7FromIDV7(&someoneElse), Name: "Private",
		}, nil).Once()

		resp, err := r.HandleGetBoard(t.Context(), projects.GetBoardInput{
			ID: pid, BoardID: bid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("a board of another project is 404", func(t *testing.T) {
		r, m, ws := boardEnv(t, pid, wsID, member)
		bid := types.NewIDV7Random()
		m.projects.On("GetBoard", mock.Anything, bid, mock.Anything).Return(projectsPkg.Board{
			ID: bid, Project: types.NewIDV7Random(), Name: "Elsewhere",
		}, nil).Once()

		_, err := r.HandleGetBoard(t.Context(), projects.GetBoardInput{
			ID: pid, BoardID: bid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, member.id),
		})
		requireRestError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HandlePatchBoard(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	owner := boardCaller{id: types.NewIDV7Random()}
	member := boardCaller{id: types.NewIDV7Random()}
	admin := boardCaller{id: types.NewIDV7Random(), projectAdmin: true}
	name := "Renamed"
	yes := true

	ownedBoard := func() projectsPkg.Board {
		return projectsPkg.Board{
			ID:      types.NewIDV7Random(),
			Project: pid,
			Owner:   types.NewNullIDV7FromIDV7(&owner.id),
			Name:    "B",
		}
	}
	orphanBoard := func() projectsPkg.Board {
		return projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid, Name: "B", Shared: true}
	}

	cases := []struct {
		name    string
		caller  boardCaller
		board   projectsPkg.Board
		rename  bool
		share   bool
		allowed bool
	}{
		{"the owner renames their board", owner, ownedBoard(), true, false, true},
		{"the owner cannot share their board", owner, ownedBoard(), false, true, false},
		{"another member cannot rename it", member, ownedBoard(), true, false, false},
		{"an admin shares someone else's board", admin, ownedBoard(), false, true, true},
		{"an admin cannot rename a board that has an owner", admin, ownedBoard(), true, false, false},
		{"an admin renames an ownerless board", admin, orphanBoard(), true, false, true},
		{"a member cannot rename an ownerless board", member, orphanBoard(), true, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, m, ws := boardEnv(t, pid, wsID, tc.caller)
			m.projects.On("GetBoard", mock.Anything, tc.board.ID, mock.Anything).Return(tc.board, nil).Once()
			in := projects.PatchBoardInput{
				ID: pid, BoardID: tc.board.ID, WorkspaceID: wsID, Workspace: ws,
				User: testhelpers.GetTestUser(t, tc.caller.id),
			}
			if tc.rename {
				in.Name = &name
			}
			if tc.share {
				in.Shared = &yes
			}
			if tc.allowed {
				m.projects.On("UpdateBoard", mock.Anything, tc.board.ID,
					mock.MatchedBy(func(p projectsPkg.UpdateBoardParams) bool {
						return (p.Name != nil) == tc.rename && (p.Shared != nil) == tc.share
					}), mock.Anything,
				).Return(tc.board, nil).Once()
			}

			_, err := r.HandlePatchBoard(t.Context(), in)
			if tc.allowed {
				require.NoError(t, err)
				return
			}
			requireRestError(t, err, resterrors.Forbidden)
		})
	}
}

func Test_Resource_HandleDeleteBoard(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	owner := boardCaller{id: types.NewIDV7Random()}
	member := boardCaller{id: types.NewIDV7Random()}
	admin := boardCaller{id: types.NewIDV7Random(), projectAdmin: true}

	cases := []struct {
		name    string
		caller  boardCaller
		owned   bool
		allowed bool
	}{
		{"the owner deletes their board", owner, true, true},
		{"another member cannot delete it", member, true, false},
		{"an admin cannot delete a board that has an owner", admin, true, false},
		{"an admin deletes an ownerless board", admin, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, m, ws := boardEnv(t, pid, wsID, tc.caller)
			b := projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid, Name: "B", Shared: !tc.owned}
			if tc.owned {
				b.Owner = types.NewNullIDV7FromIDV7(&owner.id)
			}
			m.projects.On("GetBoard", mock.Anything, b.ID, mock.Anything).Return(b, nil).Once()
			if tc.allowed {
				m.projects.On("DeleteBoard", mock.Anything, b.ID, mock.Anything).Return(nil).Once()
			}

			_, err := r.HandleDeleteBoard(t.Context(), projects.DeleteBoardInput{
				ID: pid, BoardID: b.ID, WorkspaceID: wsID, Workspace: ws,
				User: testhelpers.GetTestUser(t, tc.caller.id),
			})
			if tc.allowed {
				require.NoError(t, err)
				return
			}
			requireRestError(t, err, resterrors.Forbidden)
		})
	}
}

func Test_Resource_HandlePatchBoard_Slug(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	owner := boardCaller{id: types.NewIDV7Random()}
	member := boardCaller{id: types.NewIDV7Random()}
	admin := boardCaller{id: types.NewIDV7Random(), projectAdmin: true}
	newSlug := "team"

	for _, tc := range []struct {
		name    string
		caller  boardCaller
		allowed bool
	}{
		{"the owner changes the slug", owner, true},
		{"an admin changes the slug of a board that has an owner", admin, true},
		{"another member cannot change it", member, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m, ws := boardEnv(t, pid, wsID, tc.caller)
			b := projectsPkg.Board{
				ID:      types.NewIDV7Random(),
				Project: pid,
				Owner:   types.NewNullIDV7FromIDV7(&owner.id),
				Name:    "B",
			}
			m.projects.On("GetBoard", mock.Anything, b.ID, mock.Anything).Return(b, nil).Once()
			if tc.allowed {
				m.projects.On(
					"UpdateBoard",
					mock.Anything,
					b.ID,
					mock.MatchedBy(
						func(p projectsPkg.UpdateBoardParams) bool { return p.Slug != nil && *p.Slug == newSlug },
					),
					mock.Anything,
				).Return(b, nil).Once()
			}

			_, err := r.HandlePatchBoard(t.Context(), projects.PatchBoardInput{
				ID: pid, BoardID: b.ID, Slug: &newSlug, WorkspaceID: wsID, Workspace: ws,
				User: testhelpers.GetTestUser(t, tc.caller.id),
			})
			if tc.allowed {
				require.NoError(t, err)
				return
			}
			requireRestError(t, err, resterrors.Forbidden)
		})
	}

	for _, tc := range []struct {
		name    string
		err     error
		restErr resterrors.ErrorType
	}{
		{"an invalid slug is 422", projectsPkg.ErrInvalidBoardSlug, resterrors.InvalidRequest},
		{"a used slug is 409", projectsPkg.ErrUsedBoardSlug, resterrors.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m, ws := boardEnv(t, pid, wsID, owner)
			b := projectsPkg.Board{
				ID:      types.NewIDV7Random(),
				Project: pid,
				Owner:   types.NewNullIDV7FromIDV7(&owner.id),
				Name:    "B",
			}
			m.projects.On("GetBoard", mock.Anything, b.ID, mock.Anything).Return(b, nil).Once()
			m.projects.On("UpdateBoard", mock.Anything, b.ID, mock.Anything, mock.Anything).
				Return(projectsPkg.Board{}, tc.err).Once()

			_, err := r.HandlePatchBoard(t.Context(), projects.PatchBoardInput{
				ID: pid, BoardID: b.ID, Slug: &newSlug, WorkspaceID: wsID, Workspace: ws,
				User: testhelpers.GetTestUser(t, owner.id),
			})
			requireRestError(t, err, tc.restErr)
		})
	}
}
