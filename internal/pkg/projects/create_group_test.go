package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Create_Group(t *testing.T) {
	ws, group, pid, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	member := types.NewIDV7Random()
	creator := func(admin bool) *projects.Actor {
		return &projects.Actor{User: actor, Workspace: projects.Admin(admin)}
	}
	// expectLockGroup stages the lock of the group, found or not.
	expectLockGroup := func(m mocks, found bool) {
		rows := m.write.NewRows([]string{"id", "name"})
		if found {
			rows.AddRow(group, "Design")
		}
		m.write.ExpectQuery("-- name: LockProjectGroups").
			WithArgs([]types.IDV7{group}, ws).WillReturnRows(rows)
	}

	t.Run("a group admin creates a project in the group, whose members gain it", func(t *testing.T) {
		i, m := getInstance(t)
		now := time.Now().UTC()
		m.write.ExpectBegin()
		expectLockGroup(m, true)
		expectGroupRole(m.write, group, actor, projects.GroupRoleAdmin)
		expectNoQuotaWorkspace(t, m, ws)
		expectProjectSlugPick(m, ws, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", ws, pgtype.Text{}, pgtype.Text{}, true, "plan", false, false, pgtype.Int2{},
				pgtype.Int4{}, pgtype.Date{}, types.NewNullIDV7FromIDV7(&group)).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, ws, now, now, pgtype.Text{}, true, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, types.NewNullIDV7FromIDV7(&group), false),
			)
		expectBrokerProjectCreated(t, m, pid, ws)
		expectAdminLogProjectCreated(t, m, pid, &actor)
		m.write.ExpectQuery("-- name: SelectProjectRightsInGroup").
			WithArgs(pid, types.NewNullIDV7FromIDV7(&group)).
			WillReturnRows(m.write.NewRows([]string{"user", "is_admin"}).AddRow(actor, true).AddRow(member, false))
		users := sortedIDs([]types.IDV7{actor, member})
		for _, user := range users {
			expectAccessChanged(m, ws, user, []types.IDV7{pid}, nil)
		}
		m.write.ExpectCommit()
		expectAccessCacheDeletes(m, ws, users, []types.IDV7{pid})

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name: "Plan", Workspace: ws, Private: true, Group: &group, Creator: creator(false), Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(2), p.MemberCount())
		assert.Equal(t, int64(1), p.AdminCount())
	})

	t.Run("a missing group, or one of another workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectLockGroup(m, false)
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), projects.CreateParams{
			Name: "Plan", Workspace: ws, Group: &group, Creator: creator(true),
		})
		require.ErrorIs(t, err, projects.ErrNoSuchGroup)
	})

	t.Run("a member of the group who is not its admin", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectLockGroup(m, true)
		expectGroupRole(m.write, group, actor, projects.GroupRoleMember)
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), projects.CreateParams{
			Name: "Plan", Workspace: ws, Group: &group, Creator: creator(false),
		})
		require.ErrorIs(t, err, projects.ErrNotGroupAdmin)
	})

	t.Run("outside any group, workspace admins only", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), projects.CreateParams{Name: "Plan", Workspace: ws, Creator: creator(false)})
		require.ErrorIs(t, err, projects.ErrNotWorkspaceAdmin)
	})
}
