package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMock "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// accessProject returns a project mock, private or not, archived or not.
// IsMember and IsAdmin are set by each test: a call nobody expected fails it.
func accessProject(t *testing.T, private, archived bool) *projectsMock.Project {
	t.Helper()
	p := projectsMock.NewProject(t)
	p.On("Private").Return(private).Maybe()
	var at *time.Time
	if archived {
		at = new(time.Now())
	}
	p.On("ArchivedAt").Return(at).Maybe()
	return p
}

func Test_RequireVisible(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("public: no lookup", func(t *testing.T) {
		ws := projectsMock.NewAdminChecker(t)
		err := projects.RequireVisible(
			t.Context(),
			accessProject(t, false, false),
			projects.Actor{User: user, Workspace: ws},
		)
		require.NoError(t, err)
	})

	t.Run("private: workspace admin", func(t *testing.T) {
		ws := projectsMock.NewAdminChecker(t)
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Once()
		err := projects.RequireVisible(
			t.Context(),
			accessProject(t, true, false),
			projects.Actor{User: user, Workspace: ws},
		)
		require.NoError(t, err)
	})

	t.Run("private: member", func(t *testing.T) {
		p := accessProject(t, true, false)
		p.On("IsMember", mock.Anything, user).Return(true, nil).Once()
		err := projects.RequireVisible(t.Context(), p, projects.Actor{User: user, Workspace: projects.Admin(false)})
		require.NoError(t, err)
	})

	t.Run("private: hidden from others", func(t *testing.T) {
		p := accessProject(t, true, false)
		p.On("IsMember", mock.Anything, user).Return(false, nil).Once()
		err := projects.RequireVisible(t.Context(), p, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})

	t.Run("lookup error", func(t *testing.T) {
		ws := projectsMock.NewAdminChecker(t)
		ws.On("IsAdmin", mock.Anything, user).Return(false, assert.AnError).Once()
		err := projects.RequireVisible(
			t.Context(),
			accessProject(t, true, false),
			projects.Actor{User: user, Workspace: ws},
		)
		require.ErrorIs(t, err, assert.AnError)
		require.NotErrorIs(t, err, projects.ErrNoSuchProject)
	})
}

func Test_RequireMember(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("workspace admin, archived: no member lookup", func(t *testing.T) {
		p := accessProject(t, false, true)
		require.NoError(
			t,
			projects.RequireMember(t.Context(), p, projects.Actor{User: user, Workspace: projects.Admin(true)}),
		)
	})

	t.Run("member", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsMember", mock.Anything, user).Return(true, nil).Once()
		require.NoError(t, projects.RequireMemberToChange(t.Context(), p, projects.Actor{User: user}))
	})

	t.Run("not a member", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsMember", mock.Anything, user).Return(false, nil).Once()
		err := projects.RequireMember(t.Context(), p, projects.Actor{User: user, Workspace: projects.Admin(false)})
		require.ErrorIs(t, err, projects.ErrNotProjectMember)
	})

	t.Run("to change: archived", func(t *testing.T) {
		p := accessProject(t, false, true)
		p.On("IsMember", mock.Anything, user).Return(true, nil).Once()
		err := projects.RequireMemberToChange(t.Context(), p, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrProjectArchived)
	})

	t.Run("to change: refused before archived", func(t *testing.T) {
		p := accessProject(t, false, true)
		p.On("IsMember", mock.Anything, user).Return(false, nil).Once()
		err := projects.RequireMemberToChange(t.Context(), p, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrNotProjectMember)
	})

	t.Run("membership error", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsMember", mock.Anything, user).Return(false, assert.AnError).Once()
		require.ErrorIs(t, projects.RequireMember(t.Context(), p, projects.Actor{User: user}), assert.AnError)
	})
}

func Test_RequireAdmin(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("workspace admin: no project lookup", func(t *testing.T) {
		ws := projectsMock.NewAdminChecker(t)
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Once()
		p := accessProject(t, false, false)
		require.NoError(t, projects.RequireAdminToChange(t.Context(), p, projects.Actor{User: user, Workspace: ws}))
	})

	t.Run("project admin", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsAdmin", mock.Anything, user).Return(true, nil).Once()
		require.NoError(
			t,
			projects.RequireAdmin(t.Context(), p, projects.Actor{User: user, Workspace: projects.Admin(false)}),
		)
	})

	t.Run("member only", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsAdmin", mock.Anything, user).Return(false, nil).Once()
		err := projects.RequireAdmin(t.Context(), p, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrNotProjectAdmin)
	})

	t.Run("archived: archiving still allowed, changes refused", func(t *testing.T) {
		p := accessProject(t, false, true)
		a := projects.Actor{User: user, Workspace: projects.Admin(true)}
		require.NoError(t, projects.RequireAdmin(t.Context(), p, a))
		require.ErrorIs(t, projects.RequireAdminToChange(t.Context(), p, a), projects.ErrProjectArchived)
	})

	t.Run("is admin", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsAdmin", mock.Anything, user).Return(false, nil).Once()
		ok, err := projects.IsAdmin(t.Context(), p, projects.Actor{User: user})
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func Test_RequireBoardReadable(t *testing.T) {
	user := types.NewIDV7Random()
	other := types.NewIDV7Random()

	t.Run("shared or own: no lookup", func(t *testing.T) {
		p := accessProject(t, false, false)
		ws := projectsMock.NewAdminChecker(t)
		a := projects.Actor{User: user, Workspace: ws}
		require.NoError(t, projects.RequireBoardReadable(t.Context(), p, projects.Board{Shared: true}, a))
		own := projects.Board{Owner: types.NewNullIDV7FromIDV7(&user)}
		require.NoError(t, projects.RequireBoardReadable(t.Context(), p, own, a))
	})

	theirs := projects.Board{Owner: types.NewNullIDV7FromIDV7(&other)}

	t.Run("someone else's: project member", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsMember", mock.Anything, user).Return(true, nil).Once()
		require.NoError(t, projects.RequireBoardReadable(t.Context(), p, theirs, projects.Actor{User: user}))
	})

	t.Run("someone else's: workspace admin", func(t *testing.T) {
		p := accessProject(t, false, false)
		a := projects.Actor{User: user, Workspace: projects.Admin(true)}
		require.NoError(t, projects.RequireBoardReadable(t.Context(), p, theirs, a))
	})

	t.Run("someone else's: hidden from others", func(t *testing.T) {
		p := accessProject(t, false, false)
		p.On("IsMember", mock.Anything, user).Return(false, nil).Once()
		err := projects.RequireBoardReadable(t.Context(), p, theirs, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrNoSuchBoard)
	})
}

func Test_Instance_ProjectInWorkspace(t *testing.T) {
	t.Run("in the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

		p, err := i.VisibleProject(t.Context(), projects.Actor{User: types.NewIDV7Random()}, pDB.Workspace, pDB.ID)
		require.NoError(t, err)
		assert.Equal(t, pDB.ID, p.ID())
	})

	t.Run("another workspace", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

		_, err := i.ProjectInWorkspace(t.Context(), types.NewIDV7Random(), pDB.ID)
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})

	t.Run("missing", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, id, true)

		_, err := i.VisibleProject(t.Context(), projects.Actor{}, types.NewIDV7Random(), id)
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})
}

func Test_Instance_VisibleTask(t *testing.T) {
	expectTask := func(m mocks, tid, pid types.IDV7) {
		now := time.Now().UTC()
		m.read.ExpectQuery("-- name: SelectTaskByID").
			WithArgs(tid).
			WillReturnRows(m.read.NewRows(taskSelectRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "Task",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
					int64(
						1,
					), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0)),
			)
	}

	t.Run("visible", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		tid := types.NewIDV7Random()
		expectTask(m, tid, pDB.ID)
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

		p, task, err := i.VisibleTask(t.Context(), projects.Actor{User: types.NewIDV7Random()}, pDB.Workspace, tid)
		require.NoError(t, err)
		assert.Equal(t, pDB.ID, p.ID())
		assert.Equal(t, tid, task.ID)
	})

	t.Run("project of another workspace", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		tid := types.NewIDV7Random()
		expectTask(m, tid, pDB.ID)
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

		_, _, err := i.VisibleTask(t.Context(), projects.Actor{}, types.NewIDV7Random(), tid)
		require.ErrorIs(t, err, projects.ErrNoSuchTask)
	})

	t.Run("task of another project", func(t *testing.T) {
		i, m := getInstance(t)
		tid := types.NewIDV7Random()
		expectTask(m, tid, types.NewIDV7Random())

		_, err := i.TaskInProject(t.Context(), types.NewIDV7Random(), tid)
		require.ErrorIs(t, err, projects.ErrNoSuchTask)
	})
}
