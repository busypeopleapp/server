package projects_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

var groupColumns = []string{
	"id", "workspace", "name", "slug", "description", "lucide_icon", "private", "created_at", "updated_at",
}

// groupRow adds a group row (with its counts, role and total when `extra`
// gives them) to `rows`.
func groupRow(rows *pgxmock.Rows, id, ws types.IDV7, name string, private bool, extra ...any) *pgxmock.Rows {
	now := time.Now()
	values := []any{id, ws, name, "slug", pgtype.Text{}, pgtype.Text{}, private, now, now}
	return rows.AddRow(append(values, extra...)...)
}

// expectGroupMessage expects one broker message of type T on the group.
func expectGroupMessage[T messages.Message](m mocks, match func(T) bool) {
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(msg messages.Message) bool {
		typed, ok := msg.(T)
		return ok && match(typed)
	}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

// expectGroupLog expects one admin log entry about the group.
func expectGroupLog(m mocks, group types.IDV7, action repository.AdminLogAction) {
	m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
		return p.Action == action && p.SubjectType == repository.AdminLogSubjectTypeProjectGroup &&
			p.SubjectID == group.String()
	}), mock.Anything).Return(nil, nil).Once()
}

// expectGroupEvent expects one live event of the group.
func expectGroupEvent(m mocks, group types.IDV7, eventType string) {
	m.live.On("PublishGroup", mock.Anything, mock.Anything, mock.MatchedBy(func(e projectevents.GroupEvent) bool {
		return e.Group == group && e.Type == eventType
	})).Return(nil).Once()
}

// expectGroupScope stages the read of a group's workspace and privacy.
func expectGroupScope(conn pgxmock.PgxConnIface, group, ws types.IDV7) {
	conn.ExpectQuery("-- name: SelectProjectGroupLiveScope").WithArgs(group).
		WillReturnRows(conn.NewRows([]string{"workspace", "private"}).AddRow(ws, false))
}

// expectGroupRole stages the read of a user's membership of the group;
// `role` none means no row.
func expectGroupRole(conn pgxmock.PgxConnIface, group, user types.IDV7, role projects.GroupRole) {
	q := conn.ExpectQuery("-- name: SelectProjectGroupMember").WithArgs(group, user)
	if role == projects.GroupRoleNone {
		q.WillReturnError(db.ErrNoRows)
		return
	}
	q.WillReturnRows(conn.NewRows([]string{"group", "user", "added_on", "is_admin"}).
		AddRow(group, user, time.Now(), role == projects.GroupRoleAdmin))
}

// expectGroupProjects stages the read of the group's projects.
func expectGroupProjects(conn pgxmock.PgxConnIface, group types.IDV7, ids ...types.IDV7) {
	rows := conn.NewRows([]string{"id"})
	for _, id := range ids {
		rows.AddRow(id)
	}
	conn.ExpectQuery("-- name: SelectProjectGroupProjectIDs").WithArgs(group).WillReturnRows(rows)
}

// expectInheritedAccess stages the read of the (member, project) pairs
// only the group gives, for `user` (every member when invalid).
func expectInheritedAccess(conn pgxmock.PgxConnIface, group types.IDV7, user types.NullIDV7, pairs ...[2]types.IDV7) {
	rows := conn.NewRows([]string{"user", "project"})
	for _, p := range pairs {
		rows.AddRow(p[0], p[1])
	}
	conn.ExpectQuery("-- name: SelectProjectGroupInheritedAccess").WithArgs(group, user).WillReturnRows(rows)
}

// expectProjectEvent expects one live event of a project about `user`
// (none when nil), also sent to `also`.
func expectProjectEvent(m mocks, project types.IDV7, eventType string, user *types.IDV7, also ...types.IDV7) {
	m.live.On("Publish", mock.Anything, mock.Anything, mock.MatchedBy(func(e projectevents.Event) bool {
		raw, err := json.Marshal(e.Data)
		if err != nil {
			return false
		}
		var data struct {
			User *types.IDV7 `json:"user"`
		}
		if json.Unmarshal(raw, &data) != nil {
			return false
		}
		return e.Project == project && e.Type == eventType &&
			(user == nil) == (data.User == nil) && (user == nil || *user == *data.User) && slices.Equal(also, e.Also)
	})).Return(nil).Once()
}

// expectAccessChanged expects the projects a user gained or lost.
func expectAccessChanged(m mocks, ws, user types.IDV7, gained, lost []types.IDV7) {
	m.broker.On("Publish", mock.Anything, broker.ChannelProjects,
		mock.MatchedBy(func(msg *messages.ProjectsAccessChanged) bool {
			return msg.WorkspaceID == ws && msg.UserID == user &&
				assert.ObjectsAreEqual(gained, msg.Gained) && assert.ObjectsAreEqual(lost, msg.Lost)
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

// expectAccessCacheDeletes expects the caches of `users` on the group's
// `projects` to be cleared.
func expectAccessCacheDeletes(m mocks, ws types.IDV7, users, projectIDs []types.IDV7) {
	args := []any{mock.Anything}
	for _, user := range users {
		args = append(args, fmt.Sprintf("user_projects:%s:%s", user, ws))
		for _, project := range projectIDs {
			args = append(args, fmt.Sprintf("project_member_infos:%s:%s", user, project))
		}
	}
	for _, project := range projectIDs {
		args = append(args, fmt.Sprintf("project:id:%s", project))
	}
	m.store.On("DeleteMany", args...).Return().Once()
}

func Test_Instance_CreateGroup(t *testing.T) {
	ws, creator, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an empty name is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.CreateGroup(t.Context(), projects.CreateGroupParams{Workspace: ws, Creator: creator})
		require.ErrorIs(t, err, projects.ErrInvalidGroupName)
	})

	t.Run("creates the group, its slug and its creator as first admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockWorkspaceProjects").WithArgs(ws).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: SelectProjectGroupSlugsLike").WithArgs(ws, "design").
			WillReturnRows(m.write.NewRows([]string{"slug"}).AddRow("design"))
		m.write.ExpectQuery("-- name: InsertProjectGroup").
			WithArgs(ws, "Design", "design-2", pgtype.Text{}, pgtype.Text{}, true).
			WillReturnRows(groupRow(m.write.NewRows(groupColumns), group, ws, "Design", true))
		expectGroupMessage(m, func(msg *messages.ProjectGroupCreated) bool { return msg.GroupID == group })
		expectGroupLog(m, group, repository.AdminLogActionCreate)
		m.write.ExpectExec("-- name: InsertProjectGroupMember").WithArgs(group, creator, true).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupAddedMember) bool { return msg.UserID == creator })
		expectGroupEvent(m, group, projects.EventGroupMembersChanged)
		expectGroupMessage(m, func(msg *messages.ProjectGroupGrantAdmin) bool { return msg.UserID == creator })
		expectGroupProjects(m.write, group)
		expectGroupEvent(m, group, projects.EventGroupCreated)
		m.write.ExpectCommit()

		g, err := i.CreateGroup(t.Context(), projects.CreateGroupParams{
			Workspace: ws, Name: "Design", Private: true, Creator: creator,
		})
		require.NoError(t, err)
		assert.Equal(t, group, g.ID)
		assert.Equal(t, int64(1), g.MembersCount)
		assert.Equal(t, int64(1), g.AdminsCount)
		assert.True(t, g.Private)
	})

	t.Run("a name taken in the workspace is a conflict", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: LockWorkspaceProjects").WithArgs(ws).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: SelectProjectGroupSlugsLike").WithArgs(ws, "design").
			WillReturnRows(m.write.NewRows([]string{"slug"}))
		m.write.ExpectQuery("-- name: InsertProjectGroup").
			WithArgs(ws, "design", "design", pgtype.Text{}, pgtype.Text{}, false).
			WillReturnError(&pgconn.PgError{
				Code: pgerrcode.UniqueViolation, ConstraintName: "projects_groups_workspace_name_unique",
			})
		m.write.ExpectRollback()

		_, err := i.CreateGroup(
			t.Context(),
			projects.CreateGroupParams{Workspace: ws, Name: "design", Creator: creator},
		)
		require.ErrorIs(t, err, projects.ErrUsedGroupName)
	})
}

func Test_Instance_GetGroup(t *testing.T) {
	ws, user, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	countsColumns := append(append([]string{}, groupColumns...),
		"members_count", "admins_count", "projects_count", "caller_role")
	expectRead := func(conn pgxmock.PgxConnIface, wsAdmin, private bool, role projects.GroupRole) {
		conn.ExpectQuery("-- name: SelectProjectGroup").WithArgs(wsAdmin, user, group).
			WillReturnRows(groupRow(conn.NewRows(countsColumns), group, ws, "Design", private,
				int64(3), int64(1), int64(2), string(role)))
	}

	t.Run("an open group is read by anyone of the workspace, with its counts", func(t *testing.T) {
		i, m := getInstance(t)
		expectRead(m.read, false, false, projects.GroupRoleNone)
		g, err := i.GetGroup(t.Context(), group, projects.Actor{User: user})
		require.NoError(t, err)
		assert.Equal(t, projects.GroupRoleNone, g.MyRole)
		assert.False(t, g.CanManage)
		assert.Equal(t, int64(3), g.MembersCount)
		assert.Equal(t, int64(1), g.AdminsCount)
		assert.Equal(t, int64(2), g.ProjectsCount)
	})

	t.Run("a private group is missing to someone outside it", func(t *testing.T) {
		i, m := getInstance(t)
		expectRead(m.read, false, true, projects.GroupRoleNone)
		_, err := i.GetGroup(t.Context(), group, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrNoSuchGroup)
	})

	t.Run("a private group is read by its members", func(t *testing.T) {
		i, m := getInstance(t)
		expectRead(m.read, false, true, projects.GroupRoleAdmin)
		g, err := i.GetGroup(t.Context(), group, projects.Actor{User: user})
		require.NoError(t, err)
		assert.Equal(t, projects.GroupRoleAdmin, g.MyRole)
		assert.True(t, g.CanManage)
	})

	t.Run("a private group is read by the workspace admins", func(t *testing.T) {
		i, m := getInstance(t)
		expectRead(m.read, true, true, projects.GroupRoleNone)
		g, err := i.GetGroup(t.Context(), group, projects.Actor{User: user, Workspace: projects.Admin(true)})
		require.NoError(t, err)
		assert.True(t, g.CanManage)
	})

	t.Run("a missing group", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectGroup").WithArgs(false, user, group).WillReturnError(db.ErrNoRows)
		_, err := i.GetGroup(t.Context(), group, projects.Actor{User: user})
		require.ErrorIs(t, err, projects.ErrNoSuchGroup)
	})

	t.Run("by slug", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectGroupIDBySlug").WithArgs(ws, "design").
			WillReturnRows(m.read.NewRows([]string{"id"}).AddRow(group))
		expectRead(m.read, false, false, projects.GroupRoleMember)
		g, err := i.GetGroupBySlug(t.Context(), ws, "design", projects.Actor{User: user})
		require.NoError(t, err)
		assert.Equal(t, group, g.ID)
	})
}

func Test_Instance_ListGroups(t *testing.T) {
	i, m := getInstance(t)
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()
	columns := append(append([]string{}, groupColumns...),
		"members_count", "admins_count", "projects_count", "caller_role", "full_count")
	rows := m.read.NewRows(columns)
	groupRow(rows, types.NewIDV7Random(), ws, "Alpha", false, int64(2), int64(1), int64(4), "member", int64(2))
	groupRow(rows, types.NewIDV7Random(), ws, "Beta", true, int64(1), int64(1), int64(0), "none", int64(2))
	m.read.ExpectQuery("-- name: SelectProjectGroups").
		WithArgs(true, user, ws, int32(0), int32(20)).
		WillReturnRows(rows)

	list, total, err := i.ListGroups(
		t.Context(),
		ws,
		projects.Actor{User: user, Workspace: projects.Admin(true)},
		20,
		0,
	)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	require.Len(t, list, 2)
	assert.Equal(t, "Alpha", list[0].Name)
	assert.Equal(t, int64(4), list[0].ProjectsCount)
}

func Test_Instance_UpdateGroup(t *testing.T) {
	ws, actor, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an invalid slug is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		err := i.UpdateGroup(t.Context(), group, projects.UpdateGroupParams{Slug: new("Not a slug")})
		require.ErrorIs(t, err, projects.ErrInvalidSlug)
	})

	t.Run("changes the group, its slug under the workspace lock", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		m.write.ExpectExec("-- name: LockWorkspaceProjects").WithArgs(ws).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		m.write.ExpectQuery("-- name: UpdateProjectGroup").
			WithArgs(db.FromString("Design"), db.FromString("design"), pgtype.Text{}, pgtype.Text{}, db.FromBool(true), group).
			WillReturnRows(groupRow(m.write.NewRows(groupColumns), group, ws, "Design", true))
		expectGroupMessage(m, func(msg *messages.ProjectGroupUpdated) bool { return msg.GroupID == group })
		expectGroupEvent(m, group, projects.EventGroupUpdated)
		expectGroupLog(m, group, repository.AdminLogActionUpdate)
		m.write.ExpectCommit()

		require.NoError(t, i.UpdateGroup(t.Context(), group, projects.UpdateGroupParams{
			Name: new("Design"), Slug: new("design"), Private: new(true), Actor: &actor,
		}))
	})

	t.Run("a missing group", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateProjectGroup").
			WithArgs(db.FromString("Design"), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, group).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()
		err := i.UpdateGroup(t.Context(), group, projects.UpdateGroupParams{Name: new("Design")})
		require.ErrorIs(t, err, projects.ErrNoSuchGroup)
	})
}

// expectCopyStatuses stages the copy of the group's status `status`
// into the project as `statusCopy`, `task` moving to the copy.
func expectCopyStatuses(m mocks, project, group, status, statusCopy, task types.IDV7) {
	now := time.Now().UTC()
	m.write.ExpectQuery("-- name: SelectGroupTaskStatuses").WithArgs(group).
		WillReturnRows(m.write.NewRows(taskStatusColumns).AddRow(status, types.NullIDV7{}, "Doing", []types.IDV7{},
			true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NewNullIDV7FromIDV7(&group), true))
	m.write.ExpectQuery("-- name: InsertTaskStatus").
		WithArgs(types.NewNullIDV7FromIDV7(&project), types.NullIDV7{}, "Doing", true, pgtype.Text{}, []types.IDV7{},
			pgtype.Float8{}, pgtype.Float8{}, true).
		WillReturnRows(m.write.NewRows(taskStatusColumns).AddRow(statusCopy, types.NewNullIDV7FromIDV7(&project),
			"Doing", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, true),
		)
	m.write.ExpectQuery("-- name: RemapProjectTaskStatuses").
		WithArgs(project, []types.IDV7{status}, []types.IDV7{statusCopy}).
		WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(task))
	m.write.ExpectExec("-- name: RemapProjectBoardStatuses").
		WithArgs([]types.IDV7{status}, []types.IDV7{statusCopy}, project).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	expectStatusesAnnounced(m, project, []types.IDV7{task})
}

func Test_Instance_DeleteGroup(t *testing.T) {
	ws, actor, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("tells its audience, deletes it, and its members lose what it alone gave", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		inherited, direct := types.NewIDV7Random(), types.NewIDV7Random()
		p1, p2 := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		expectGroupProjects(m.write, group, p1, p2)
		// `inherited` only has p1 through the group; `direct` is a direct
		// member of both.
		expectInheritedAccess(m.write, group, types.NullIDV7{}, [2]types.IDV7{inherited, p1})
		m.write.ExpectQuery("-- name: SelectProjectGroupMemberIDs").WithArgs(group).
			WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(inherited).AddRow(direct))
		// Each project leaves with copies of the group's categories it uses,
		// and p1, using the group's statuses, with a copy of them.
		m.write.ExpectQuery("-- name: LockProjectGroups").WithArgs([]types.IDV7{group}, ws).
			WillReturnRows(m.write.NewRows([]string{"id", "name"}).AddRow(group, "Old"))
		m.write.ExpectQuery("-- name: SelectGroupInheritingProjects").WithArgs(group).
			WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(p1))
		status, statusCopy, task := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		for _, p := range []types.IDV7{p1, p2} {
			plan := &labels.GroupMove{Project: p, From: &group}
			expectPlanLabels(m, p, &group, nil, plan)
			m.labels.On("ApplyGroupMove", mock.Anything, plan, mock.Anything).
				Return(map[types.IDV7]types.IDV7{}, nil).Once()
			expectProjectEvent(m, p, projects.EventLabelsChanged, nil)
			statuses := "null"
			if p == p1 {
				expectCopyStatuses(m, p1, group, status, statusCopy, task)
				m.write.ExpectExec("-- name: SetProjectStatusesFromGroup").WithArgs(false, p1).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				statuses = `{"kind":"copied"}`
			}
			expectGroupActivity(m, actor, p, group, `{"from":{"id":"`+group.String()+`","name":"Old"},"to":null,`+
				`"labels":{"matched":[],"copied":[]},"statuses":`+statuses+`,"reason":"group_deleted"}`)
		}
		expectGroupEvent(m, group, projects.EventGroupDeleted)
		m.write.ExpectExec("-- name: DeleteProjectGroup").WithArgs(group).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupDeleted) bool {
			return msg.GroupID == group && msg.WorkspaceID == ws
		})
		expectReleaseMemberBoards(m, p1, inherited)
		for _, p := range []types.IDV7{p1, p2} {
			expectGroupMessage(m, func(msg *messages.ProjectUpdated) bool { return msg.ProjectID == p })
		}
		expectProjectEvent(m, p1, projects.EventProjectUpdated, nil, inherited)
		expectProjectEvent(m, p2, projects.EventProjectUpdated, nil)
		expectAccessChanged(m, ws, inherited, nil, []types.IDV7{p1})
		expectGroupLog(m, group, repository.AdminLogActionDelete)
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, []types.IDV7{inherited, direct}, []types.IDV7{p1, p2})

		require.NoError(t, i.DeleteGroup(t.Context(), group, &actor))
	})

	t.Run("a missing group", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectGroupLiveScope").WithArgs(group).WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.DeleteGroup(t.Context(), group, &actor), projects.ErrNoSuchGroup)
	})
}

func Test_Instance_GroupMembers(t *testing.T) {
	ws, user, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	p1, p2 := types.NewIDV7Random(), types.NewIDV7Random()
	activeMember := func(m mocks, active bool) {
		present := []types.IDV7{}
		if active {
			present = []types.IDV7{user}
		}
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{user}, mock.Anything).
			Return(present, nil).Once()
	}

	t.Run("a user outside the workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		activeMember(m, false)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddGroupMember(t.Context(), group, user, false), projects.ErrInvalidUser)
	})

	t.Run("adds a member, who gains the projects they are not a direct member of", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		activeMember(m, true)
		m.write.ExpectExec("-- name: InsertProjectGroupMember").WithArgs(group, user, false).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupAddedMember) bool { return msg.UserID == user })
		expectGroupEvent(m, group, projects.EventGroupMembersChanged)
		expectGroupProjects(m.write, group, p1, p2)
		expectInheritedAccess(m.write, group, types.NewNullIDV7FromIDV7(&user), [2]types.IDV7{user, p1})
		expectProjectEvent(m, p1, projects.EventMemberAdded, &user)
		expectProjectEvent(m, p2, projects.EventMemberUpdated, &user)
		expectAccessChanged(m, ws, user, []types.IDV7{p1}, nil)
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, []types.IDV7{user}, []types.IDV7{p1, p2})
		require.NoError(t, i.AddGroupMember(t.Context(), group, user, false))
	})

	t.Run("adding a member again changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		activeMember(m, true)
		m.write.ExpectExec("-- name: InsertProjectGroupMember").WithArgs(group, user, false).
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		m.write.ExpectCommit()
		require.NoError(t, i.AddGroupMember(t.Context(), group, user, false))
	})

	t.Run("removes a member, who loses the projects only the group gave", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		expectGroupProjects(m.write, group, p1, p2)
		expectInheritedAccess(m.write, group, types.NewNullIDV7FromIDV7(&user), [2]types.IDV7{user, p1})
		m.write.ExpectExec("-- name: DeleteProjectGroupMember").WithArgs(group, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupRemovedMember) bool { return msg.UserID == user })
		expectGroupEvent(m, group, projects.EventGroupMembersChanged)
		expectReleaseMemberBoards(m, p1, user)
		expectProjectEvent(m, p1, projects.EventMemberRemoved, &user, user)
		expectProjectEvent(m, p2, projects.EventMemberUpdated, &user)
		expectAccessChanged(m, ws, user, nil, []types.IDV7{p1})
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, []types.IDV7{user}, []types.IDV7{p1, p2})
		require.NoError(t, i.RemoveGroupMember(t.Context(), group, user))
	})

	t.Run("removing a non-member changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectGroupScope(m.write, group, ws)
		expectGroupProjects(m.write, group)
		m.write.ExpectExec("-- name: DeleteProjectGroupMember").WithArgs(group, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectCommit()
		require.NoError(t, i.RemoveGroupMember(t.Context(), group, user))
	})

	t.Run("makes a member admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateProjectGroupMemberAdmin").WithArgs(true, group, user).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupGrantAdmin) bool { return msg.UserID == user })
		expectGroupEvent(m, group, projects.EventGroupMembersChanged)
		expectGroupScope(m.write, group, ws)
		expectGroupProjects(m.write, group, p1)
		expectProjectEvent(m, p1, projects.EventMemberUpdated, &user)
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, []types.IDV7{user}, []types.IDV7{p1})
		require.NoError(t, i.SetGroupAdmin(t.Context(), group, user))
	})

	t.Run("making admin someone outside the group adds them as admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateProjectGroupMemberAdmin").WithArgs(true, group, user).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		expectGroupScope(m.write, group, ws)
		activeMember(m, true)
		m.write.ExpectExec("-- name: InsertProjectGroupMember").WithArgs(group, user, true).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupAddedMember) bool { return msg.UserID == user })
		expectGroupEvent(m, group, projects.EventGroupMembersChanged)
		expectGroupMessage(m, func(msg *messages.ProjectGroupGrantAdmin) bool { return msg.UserID == user })
		expectGroupProjects(m.write, group)
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, []types.IDV7{user}, nil)
		require.NoError(t, i.SetGroupAdmin(t.Context(), group, user))
	})

	t.Run("revokes an admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateProjectGroupMemberAdmin").WithArgs(false, group, user).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectGroupMessage(m, func(msg *messages.ProjectGroupRevokeAdmin) bool { return msg.UserID == user })
		expectGroupEvent(m, group, projects.EventGroupMembersChanged)
		expectGroupScope(m.write, group, ws)
		expectGroupProjects(m.write, group, p1)
		expectProjectEvent(m, p1, projects.EventMemberUpdated, &user)
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, []types.IDV7{user}, []types.IDV7{p1})
		require.NoError(t, i.UnsetGroupAdmin(t.Context(), group, user))
	})

	t.Run("revoking a non-admin changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpdateProjectGroupMemberAdmin").WithArgs(false, group, user).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.write.ExpectCommit()
		require.NoError(t, i.UnsetGroupAdmin(t.Context(), group, user))
	})
}

func Test_Instance_CanManageGroup(t *testing.T) {
	user, group := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a workspace admin", func(t *testing.T) {
		i, _ := getInstance(t)
		ok, err := i.CanManageGroup(t.Context(), group, projects.Actor{User: user, Workspace: projects.Admin(true)})
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("an admin of the group", func(t *testing.T) {
		i, m := getInstance(t)
		expectGroupRole(m.read, group, user, projects.GroupRoleAdmin)
		require.NoError(t, i.RequireGroupAdmin(t.Context(), group, projects.Actor{User: user}))
	})

	t.Run("a plain member", func(t *testing.T) {
		i, m := getInstance(t)
		expectGroupRole(m.read, group, user, projects.GroupRoleMember)
		require.ErrorIs(
			t,
			i.RequireGroupAdmin(t.Context(), group, projects.Actor{User: user}),
			projects.ErrNotGroupAdmin,
		)
	})
}
