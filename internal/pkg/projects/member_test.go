package projects_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

// expectCacheMemberInfos stages a cache.Once mock for GetMemberInfos. Pass
// `returnErr = nil` to let the closure run the underlying DB call (the
// caller stages the SQL row or `pgx.ErrNoRows` on the read mock). The
// closure converts a missing row into a cached negative result
// (`ProjectMemberInfos{Member:false}`), so non-member checks no longer
// re-hit the DB on subsequent calls. Pass any non-nil error to model a
// real cache failure that short-circuits before the closure runs.
func expectCacheMemberInfos(
	t testing.TB,
	store *cachestoreMock.Storer,
	user, project types.IDV7,
	returnErr error,
) {
	t.Helper()

	var infos *projects.ProjectMemberInfos
	exp := store.On(
		"Once",
		mock.Anything,
		fmt.Sprintf("project_member_infos:%s:%s", user.String(), project.String()),
		&infos,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	)

	if returnErr != nil {
		exp.Return(returnErr).Once()
		return
	}

	exp.Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(context.Background())
		require.NoError(t, err)
		got, ok := v.(*projects.ProjectMemberInfos)
		require.True(t, ok)
		dest := args.Get(2).(**projects.ProjectMemberInfos)
		*dest = got
	}).Once()
}

func Test_Project_GetMemberInfos(t *testing.T) {
	p, m := getProject(t)
	date := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("happy path", func(t *testing.T) {
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnRows(
				memberInfosRow(m.read, p.ID(), userID, date, projects.Membership{Direct: true}),
			)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		infos, err := p.GetMemberInfos(t.Context(), userID)
		require.NoError(t, err)
		require.NotNil(t, infos)
		assert.True(t, infos.Member)
		assert.False(t, infos.Admin)
		assert.Equal(t, date, infos.Since)
	})

	t.Run("not member is cached as a negative result", func(t *testing.T) {
		userID := types.NewIDV7Random()

		// SelectUserProjectInfos returns ErrNoRows; the closure converts
		// that into a `{Member:false}` value that is cached. We assert
		// `infos.Member == false` rather than `infos == nil`.
		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnError(db.ErrNoRows)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		infos, err := p.GetMemberInfos(t.Context(), userID)
		require.NoError(t, err)
		require.NotNil(t, infos)
		assert.False(t, infos.Member)
		assert.False(t, infos.Admin)
	})

	t.Run("cache error", func(t *testing.T) {
		// A real cache failure (not a missing row) short-circuits with
		// db.ErrDB and returns a nil ProjectMemberInfos.
		userID := types.NewIDV7Random()

		expectCacheMemberInfos(t, m.store, userID, p.ID(), assert.AnError)

		infos, err := p.GetMemberInfos(t.Context(), userID)
		require.ErrorIs(t, err, db.ErrDB)
		require.Nil(t, infos)
	})
}

func Test_Project_IsAdmin(t *testing.T) {
	p, m := getProject(t)
	date := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("admin", func(t *testing.T) {
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnRows(
				memberInfosRow(m.read, p.ID(), userID, date, projects.Membership{Direct: true, DirectAdmin: true}),
			)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		isAdmin, err := p.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		assert.True(t, isAdmin)
	})

	t.Run("member but not admin", func(t *testing.T) {
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnRows(
				memberInfosRow(m.read, p.ID(), userID, date, projects.Membership{Direct: true}),
			)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		isAdmin, err := p.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isAdmin)
	})

	t.Run("not member returns false from cached negative", func(t *testing.T) {
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnError(db.ErrNoRows)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		isAdmin, err := p.IsAdmin(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isAdmin)
	})
}

func Test_Project_IsMember(t *testing.T) {
	p, m := getProject(t)
	date := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("member", func(t *testing.T) {
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnRows(
				memberInfosRow(m.read, p.ID(), userID, date, projects.Membership{Direct: true}),
			)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		isMember, err := p.IsMember(t.Context(), userID)
		require.NoError(t, err)
		assert.True(t, isMember)
	})

	t.Run("not a member returns false from cached negative", func(t *testing.T) {
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectUserProjectInfos").
			WithArgs(userID, p.ID()).
			WillReturnError(db.ErrNoRows)
		expectCacheMemberInfos(t, m.store, userID, p.ID(), nil)

		isMember, err := p.IsMember(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, isMember)
	})
}

func Test_Instance_AddMember(t *testing.T) {
	t.Run("happy path admin", func(t *testing.T) {
		i, m := getInstance(t)
		// Use the fixture pid/workspace so the post-commit Get(project)
		// returns a known workspace and we can assert the user-projects
		// cache key.
		pDB := testhelpers.GetTestDBProject(t)
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, nil)
		m.write.ExpectQuery("-- name: InsertUserProject").
			WithArgs(userID, pDB.ID, true).
			WillReturnRows(
				m.write.NewRows([]string{"user", "project", "added_on", "is_admin"}).
					AddRow(userID, pDB.ID, time.Now().UTC(), true),
			)
		// AddMember(... isAdmin=true) emits BOTH the member-added pair
		// (broker + activity) AND the admin-grant pair (broker +
		// activity) so consumers see the full role transition without
		// joining users_projects. The activity feed has fully replaced
		// the previous admin_logs entries for member / admin events.
		expectBrokerProjectMember(t, m, pDB.ID, userID, true)
		expectActivityProjectMember(t, m, pDB.ID, userID, actor, true)
		expectBrokerProjectAdmin(t, m, pDB.ID, userID, true)
		expectActivityProjectAdmin(t, m, pDB.ID, userID, actor, true)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pDB.ID.String()),
		).Return().Once()
		// Post-commit invalidation: Get(project) routes through the read
		// connection (no tx after commit), then invalidate the user-
		// projects list for (user, workspace) and the project row itself
		// so MemberCount/AdminCount get refreshed on next Get.
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("user_projects:%s:%s", userID.String(), pDB.Workspace.String()),
		).Return().Once()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project:id:%s", pDB.ID.String()),
		).Return().Once()

		err := i.AddMember(t.Context(), pDB.ID, userID, true, &actor)
		require.NoError(t, err)
	})

	t.Run("already a member is a no-op", func(t *testing.T) {
		// The unique index on users_projects(user, project) is the source of
		// truth: we attempt the insert directly and treat a unique violation
		// as "already a member", skipping publish/log/commit/cache-invalidate.
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, nil)
		m.write.ExpectQuery("-- name: InsertUserProject").
			WithArgs(userID, pid, false).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		err := i.AddMember(t.Context(), pid, userID, false, nil)
		require.NoError(t, err)
	})

	t.Run("insert error other than unique violation surfaces", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, nil)
		m.write.ExpectQuery("-- name: InsertUserProject").
			WithArgs(userID, pid, false).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.AddMember(t.Context(), pid, userID, false, nil)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to add member to project")
	})
}

func Test_Instance_RemoveMember(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, &projects.Membership{Direct: true})
		m.write.ExpectExec("-- name: DeleteUserProject").
			WithArgs(userID, pDB.ID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		// The leaving member's boards are released.
		expectReleaseMemberBoards(m, pDB.ID, userID)
		// RemoveMember does NOT emit a revoke-admin pair: the prior
		// role isn't fetched from `users_projects` before the delete.
		// `actor == nil` here, so no activity row is written either —
		// the production code skips the activity recording in that
		// case (see `recordMemberActivity`).
		expectBrokerProjectMember(t, m, pDB.ID, userID, false)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pDB.ID.String()),
		).Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("user_projects:%s:%s", userID.String(), pDB.Workspace.String()),
		).Return().Once()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project:id:%s", pDB.ID.String()),
		).Return().Once()

		err := i.RemoveMember(t.Context(), pDB.ID, userID, nil)
		require.NoError(t, err)
	})

	t.Run("with an actor records a member delete activity", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, &projects.Membership{Direct: true})
		m.write.ExpectExec("-- name: DeleteUserProject").
			WithArgs(userID, pDB.ID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		// The leaving member's boards are released.
		expectReleaseMemberBoards(m, pDB.ID, userID)
		expectBrokerProjectMember(t, m, pDB.ID, userID, false)
		expectActivityProjectMember(t, m, pDB.ID, userID, actor, false)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pDB.ID.String()),
		).Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("user_projects:%s:%s", userID.String(), pDB.Workspace.String()),
		).Return().Once()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project:id:%s", pDB.ID.String()),
		).Return().Once()

		err := i.RemoveMember(t.Context(), pDB.ID, userID, &actor)
		require.NoError(t, err)
	})

	t.Run("not a member is a no-op", func(t *testing.T) {
		// No row deleted: no broker message, no activity, no commit and no
		// cache invalidation, even with an actor.
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		actor := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{Direct: true})
		m.write.ExpectExec("-- name: DeleteUserProject").
			WithArgs(userID, pid).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectRollback()

		err := i.RemoveMember(t.Context(), pid, userID, &actor)
		require.NoError(t, err)
	})

	t.Run("delete error surfaces", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{Direct: true})
		m.write.ExpectExec("-- name: DeleteUserProject").
			WithArgs(userID, pid).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.RemoveMember(t.Context(), pid, userID, nil)
		require.ErrorContains(t, err, "failed to remove member from project")
	})

	t.Run("project deleted between commit and invalidation skips user_projects delete", func(t *testing.T) {
		// If Get(project) returns ErrNoSuchProject after the membership
		// row is removed, we log+skip the user_projects invalidation.
		// The cache will self-heal at TTL.
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{Direct: true})
		m.write.ExpectExec("-- name: DeleteUserProject").
			WithArgs(userID, pid).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		// The leaving member's boards are released.
		expectReleaseMemberBoards(m, pid, userID)
		expectBrokerProjectMember(t, m, pid, userID, false)
		// nil actor → no activity recorded.
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pid.String()),
		).Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pid, true)
		// project:id:* invalidation still runs after the user_projects
		// branch was skipped — the cache.Delete is harmless if the key
		// does not exist.
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project:id:%s", pid.String()),
		).Return().Once()

		err := i.RemoveMember(t.Context(), pid, userID, nil)
		require.NoError(t, err)
	})
}

func Test_Instance_SetAdmin(t *testing.T) {
	t.Run("a project member becomes admin", func(t *testing.T) {
		i, m := getInstance(t)
		pid, userID, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{Direct: true})
		expectUpsertAdmin(m.write, pid, userID, 1)
		expectBrokerProjectAdmin(t, m, pid, userID, true)
		expectActivityProjectAdmin(t, m, pid, userID, actor, true)
		m.write.ExpectCommit()
		expectMemberCacheDeletes(m, pid, userID)

		require.NoError(t, i.SetAdmin(t.Context(), pid, userID, &actor))
	})

	t.Run("an own admin already is a no-op", func(t *testing.T) {
		i, m := getInstance(t)
		pid, userID := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{Direct: true, DirectAdmin: true})
		expectUpsertAdmin(m.write, pid, userID, 0)
		m.write.ExpectCommit()
		expectMemberCacheDeletes(m, pid, userID)

		require.NoError(t, i.SetAdmin(t.Context(), pid, userID, nil))
	})

	t.Run("an admin through the group gets an own admin right, with no grant", func(t *testing.T) {
		i, m := getInstance(t)
		pid, userID := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{GroupMember: true, GroupAdmin: true})
		expectUpsertAdmin(m.write, pid, userID, 1)
		m.write.ExpectCommit()
		expectMemberCacheDeletes(m, pid, userID)

		require.NoError(t, i.SetAdmin(t.Context(), pid, userID, nil))
	})

	t.Run("a workspace member who is not a project member joins it as admin", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		userID, actor := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, nil)
		testhelpers.ExpectCacheGetProject(t, m.store, m.write, pDB.ID)
		m.workspaces.On("ActiveMembersIn", mock.Anything, pDB.Workspace, []types.IDV7{userID}, mock.Anything).
			Return([]types.IDV7{userID}, nil).Once()
		expectUpsertAdmin(m.write, pDB.ID, userID, 1)
		expectBrokerProjectMember(t, m, pDB.ID, userID, true)
		expectActivityProjectMember(t, m, pDB.ID, userID, actor, true)
		expectBrokerProjectAdmin(t, m, pDB.ID, userID, true)
		expectActivityProjectAdmin(t, m, pDB.ID, userID, actor, true)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pDB.ID.String())).Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("user_projects:%s:%s", userID.String(), pDB.Workspace.String())).Return().Once()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pDB.ID.String())).Return().Once()

		require.NoError(t, i.SetAdmin(t.Context(), pDB.ID, userID, &actor))
	})

	t.Run("someone outside the workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, nil)
		testhelpers.ExpectCacheGetProject(t, m.store, m.write, pDB.ID)
		m.workspaces.On("ActiveMembersIn", mock.Anything, pDB.Workspace, []types.IDV7{userID}, mock.Anything).
			Return([]types.IDV7{}, nil).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.SetAdmin(t.Context(), pDB.ID, userID, nil), projects.ErrInvalidUser)
	})
}

func Test_Instance_UnsetAdmin(t *testing.T) {
	t.Run("an own admin loses the right", func(t *testing.T) {
		i, m := getInstance(t)
		pid, userID := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID, &projects.Membership{Direct: true, DirectAdmin: true})
		m.write.ExpectExec("-- name: UpdateUserProjectAdmin").
			WithArgs(userID, pid, false).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerProjectAdmin(t, m, pid, userID, false)
		// nil actor → no activity recorded.
		m.write.ExpectCommit()
		expectMemberCacheDeletes(m, pid, userID)

		require.NoError(t, i.UnsetAdmin(t.Context(), pid, userID, nil))
	})

	t.Run("an admin right of the group only is refused, naming the group", func(t *testing.T) {
		i, m := getInstance(t)
		pDB, group := projectInGroup(t)
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, &projects.Membership{GroupMember: true, GroupAdmin: true})
		testhelpers.ExpectCacheGetProjectRow(t, m.store, m.write, pDB)
		expectGroupRefs(m.write, group, "Design")
		m.write.ExpectRollback()

		err := i.UnsetAdmin(t.Context(), pDB.ID, userID, nil)
		require.ErrorIs(t, err, projects.ErrProjectAdminInherited)
		inherited, ok := errors.AsType[*projects.InheritedError](err)
		require.True(t, ok)
		assert.Equal(t, group, inherited.Group.ID)
		assert.Equal(t, "Design", inherited.Group.Name)
	})

	t.Run("an admin of both keeps the group's right", func(t *testing.T) {
		i, m := getInstance(t)
		pid, userID := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pid, userID,
			&projects.Membership{Direct: true, DirectAdmin: true, GroupMember: true, GroupAdmin: true})
		m.write.ExpectExec("-- name: UpdateUserProjectAdmin").
			WithArgs(userID, pid, false).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		// No revoke message: they stay admin.
		m.write.ExpectCommit()
		expectMemberCacheDeletes(m, pid, userID)

		require.NoError(t, i.UnsetAdmin(t.Context(), pid, userID, nil))
	})
}

func Test_Instance_RemoveMember_Inherited(t *testing.T) {
	t.Run("a member through the group only is refused, naming the group", func(t *testing.T) {
		i, m := getInstance(t)
		pDB, group := projectInGroup(t)
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, &projects.Membership{GroupMember: true})
		testhelpers.ExpectCacheGetProjectRow(t, m.store, m.write, pDB)
		expectGroupRefs(m.write, group, "Design")
		m.write.ExpectRollback()

		err := i.RemoveMember(t.Context(), pDB.ID, userID, nil)
		require.ErrorIs(t, err, projects.ErrProjectMemberInherited)
	})

	t.Run("a member of both loses the own membership and keeps access", func(t *testing.T) {
		i, m := getInstance(t)
		pDB := testhelpers.GetTestDBProject(t)
		userID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectMembership(m.write, pDB.ID, userID, &projects.Membership{Direct: true, GroupMember: true})
		m.write.ExpectExec("-- name: DeleteUserProject").
			WithArgs(userID, pDB.ID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		// No board released, no removal message: they stay a member.
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pDB.ID.String())).Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)
		m.store.On("Delete", mock.Anything,
			fmt.Sprintf("user_projects:%s:%s", userID.String(), pDB.Workspace.String())).Return().Once()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pDB.ID.String())).Return().Once()

		require.NoError(t, i.RemoveMember(t.Context(), pDB.ID, userID, nil))
	})
}

// memberInfosRow returns a projects_members row of the user in the project.
func memberInfosRow(
	conn pgxmock.PgxConnIface,
	project, user types.IDV7,
	since time.Time,
	ms projects.Membership,
) *pgxmock.Rows {
	return conn.NewRows([]string{
		"project", "user", "is_admin", "added_on", "direct", "direct_admin", "group_member", "group_admin",
	}).AddRow(project, user, ms.DirectAdmin || ms.GroupAdmin, since,
		ms.Direct, ms.DirectAdmin, ms.GroupMember, ms.GroupAdmin)
}

// expectMembership stages the read of the user's membership of the
// project in a change; nil means they are not a member.
func expectMembership(conn pgxmock.PgxConnIface, project, user types.IDV7, ms *projects.Membership) {
	q := conn.ExpectQuery("-- name: SelectUserProjectInfos").WithArgs(user, project)
	if ms == nil {
		q.WillReturnError(db.ErrNoRows)
		return
	}
	q.WillReturnRows(memberInfosRow(conn, project, user, time.Now(), *ms))
}

// expectUpsertAdmin stages the grant of an own admin right, changing
// `rows` rows.
func expectUpsertAdmin(conn pgxmock.PgxConnIface, project, user types.IDV7, rows int64) {
	conn.ExpectExec("-- name: UpsertUserProjectAdmin").WithArgs(user, project).
		WillReturnResult(pgxmock.NewResult("INSERT", rows))
}

// expectMemberCacheDeletes expects the cache of the user's membership and
// of the project to be cleared.
func expectMemberCacheDeletes(m mocks, project, user types.IDV7) {
	m.store.On("Delete", mock.Anything,
		fmt.Sprintf("project_member_infos:%s:%s", user.String(), project.String())).Return().Once()
	m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", project.String())).Return().Once()
}

// projectInGroup returns a project row in a new group, and the group.
func projectInGroup(t *testing.T) (*repository.Project, types.IDV7) {
	t.Helper()
	pDB := testhelpers.GetTestDBProject(t, types.NewIDV7Random())
	group := types.NewIDV7Random()
	pDB.ProjectGroup = types.NewNullIDV7FromIDV7(&group)
	return pDB, group
}

// expectGroupRefs stages the read of a group's name as projects name it.
func expectGroupRefs(conn pgxmock.PgxConnIface, group types.IDV7, name string) {
	conn.ExpectQuery("-- name: SelectProjectGroupRefs").WithArgs(types.IDV7{}, []types.IDV7{group}).
		WillReturnRows(conn.NewRows([]string{"id", "name", "slug", "lucide_icon", "private", "caller_member"}).
			AddRow(group, name, "design", pgtype.Text{}, false, false))
}

func expectBrokerProjectMember(t testing.TB, m mocks, pid, userID types.IDV7, added bool) {
	t.Helper()
	if added {
		m.broker.On("Publish",
			mock.Anything,
			broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.ProjectAddedMember) bool {
				return msg.ProjectID == pid && msg.UserID == userID
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
	} else {
		m.broker.On("Publish",
			mock.Anything,
			broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.ProjectRemovedMember) bool {
				return msg.ProjectID == pid && msg.UserID == userID
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
	}
}

// expectActivityProjectMember stages the InsertProjectActivity write
// for a member add (toggle=true) or remove (toggle=false). The actor
// is always non-nil here — the production code skips the activity
// when actor == nil, so callers that pass nil should NOT call this.
func expectActivityProjectMember(
	t testing.TB,
	m mocks,
	pid, userID, actor types.IDV7,
	added bool,
) {
	t.Helper()
	action := repository.ProjectActivityActionCreate
	if !added {
		action = repository.ProjectActivityActionDelete
	}
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, pid, repository.ProjectActivitySubjectMember, userID, action, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
		WillReturnRows(
			m.write.NewRows([]string{
				"id",
				"user",
				"project",
				"subject",
				"subject_id",
				"action",
				"created_at",
				"details",
				"via_app",
				"via_app_name",
				"parent",
				"thread",
				"previous_milestone",
				"previous_milestone_name",
				"previous_sprint",
				"status_from",
				"status_from_name",
				"status_to",
				"status_to_name",
			}).AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), pid,
				repository.ProjectActivitySubjectMember, userID, action, time.Now().UTC(), pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
		)
}

func expectBrokerProjectAdmin(t testing.TB, m mocks, pid, userID types.IDV7, granted bool) {
	t.Helper()
	if granted {
		m.broker.On("Publish",
			mock.Anything,
			broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.ProjectGrantAdmin) bool {
				return msg.ProjectID == pid && msg.UserID == userID
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
	} else {
		m.broker.On("Publish",
			mock.Anything,
			broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.ProjectRevokeAdmin) bool {
				return msg.ProjectID == pid && msg.UserID == userID
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
	}
}

// expectActivityProjectAdmin stages the InsertProjectActivity write
// for SetAdmin (granted=true) / UnsetAdmin (granted=false). Like
// expectActivityProjectMember, only call when actor is non-nil.
func expectActivityProjectAdmin(
	t testing.TB,
	m mocks,
	pid, userID, actor types.IDV7,
	granted bool,
) {
	t.Helper()
	action := repository.ProjectActivityActionCreate
	if !granted {
		action = repository.ProjectActivityActionDelete
	}
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, pid, repository.ProjectActivitySubjectAdmin, userID, action, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
		WillReturnRows(
			m.write.NewRows([]string{
				"id",
				"user",
				"project",
				"subject",
				"subject_id",
				"action",
				"created_at",
				"details",
				"via_app",
				"via_app_name",
				"parent",
				"thread",
				"previous_milestone",
				"previous_milestone_name",
				"previous_sprint",
				"status_from",
				"status_from_name",
				"status_to",
				"status_to_name",
			}).AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), pid,
				repository.ProjectActivitySubjectAdmin, userID, action, time.Now().UTC(), pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
		)
}

func Test_Instance_AddMemberWithWorkspace(t *testing.T) {
	i, m := getInstance(t)
	pDB := testhelpers.GetTestDBProject(t)
	userID, actor := types.NewIDV7Random(), types.NewIDV7Random()

	m.write.ExpectBegin()
	expectMembership(m.write, pDB.ID, userID, nil)
	m.write.ExpectQuery("-- name: InsertUserProject").
		WithArgs(userID, pDB.ID, false).
		WillReturnRows(m.write.NewRows([]string{"user", "project", "added_on", "is_admin"}).
			AddRow(userID, pDB.ID, time.Now().UTC(), false))
	// The workspace's mail lists the project: the event says so.
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.ProjectAddedMember) bool {
			return msg.ProjectID == pDB.ID && msg.UserID == userID && msg.WithWorkspace
		}), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	expectActivityProjectMember(t, m, pDB.ID, userID, actor, true)
	m.write.ExpectCommit()
	m.store.On("Delete", mock.Anything,
		fmt.Sprintf("project_member_infos:%s:%s", userID.String(), pDB.ID.String())).Return().Once()
	testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)
	m.store.On("Delete", mock.Anything,
		fmt.Sprintf("user_projects:%s:%s", userID.String(), pDB.Workspace.String())).Return().Once()
	m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pDB.ID.String())).Return().Once()

	require.NoError(t, i.AddMemberWithWorkspace(t.Context(), pDB.ID, userID, &actor))
}
