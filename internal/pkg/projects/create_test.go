package projects_test

import (
	"testing"
	"time"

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
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// expectDefaultTaskStatusSeeds stages the two InsertTaskStatus
// expectations performed by `seedDefaultTaskStatuses` after a
// successful project insert: "In progress" (from_todo=true) and
// "Done" (after_statuses=[in_progress.id], completing tasks). NULL on a task is the
// implicit "todo" so we do NOT seed a Todo status.
func expectDefaultTaskStatusSeeds(t testing.TB, m mocks, pid types.IDV7) {
	t.Helper()
	expectNamedTaskStatusSeeds(t, m, pid, "In progress", "Done")
}

// expectNamedTaskStatusSeeds is expectDefaultTaskStatusSeeds with the names
// the two statuses are expected to have.
func expectNamedTaskStatusSeeds(t testing.TB, m mocks, pid types.IDV7, inProgress, done string) {
	t.Helper()
	now := time.Now().UTC()
	cols := []string{
		"id", "project", "name", "after_statuses", "from_todo",
		"color", "created_at", "updated_at", "visual_editor_x", "visual_editor_y", "project_group", "completes",
	}
	inProgressID := types.NewIDV7Random()
	doneID := types.NewIDV7Random()

	m.write.ExpectQuery("-- name: InsertTaskStatus").
		WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, inProgress, true, pgtype.Text{}, []types.IDV7{}, pgtype.Float8{}, pgtype.Float8{}, false).
		WillReturnRows(m.write.NewRows(cols).
			AddRow(inProgressID, types.NewNullIDV7FromIDV7(&pid), inProgress, []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
		)

	m.write.ExpectQuery("-- name: InsertTaskStatus").
		WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, done, false, pgtype.Text{}, []types.IDV7{inProgressID}, pgtype.Float8{}, pgtype.Float8{}, true).
		WillReturnRows(m.write.NewRows(cols).
			AddRow(doneID, types.NewNullIDV7FromIDV7(&pid), done, []types.IDV7{inProgressID}, false, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, true),
		)
}

// expectNoQuotaWorkspace stages the Workspaces.Get call performed by the
// quota check and returns a workspace whose `Quota()` is invalid (no
// plan assigned), short-circuiting the rest of the check.
func expectNoQuotaWorkspace(t testing.TB, m mocks, wsID types.IDV7) {
	t.Helper()

	w := wsMock.NewWorkspace(t)
	w.On("Plan").Return(types.NullIDV7{}).Maybe()
	m.workspaces.On(
		"Get",
		mock.Anything,
		wsID,
		mock.Anything,
	).Return(w, nil).Once()
}

// expectQuotaWorkspace stages the Workspaces.Get call returning a workspace
// with a plan assigned, and the Plans.Get call that resolves it. The
// returned quota carries the given Projects() limit (nil = no limit).
func expectQuotaWorkspace(t testing.TB, m mocks, wsID, planID types.IDV7, limit *int32) {
	t.Helper()

	w := wsMock.NewWorkspace(t)
	w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Maybe()
	m.workspaces.On(
		"Get",
		mock.Anything,
		wsID,
		mock.Anything,
	).Return(w, nil).Once()

	q := plans.PlanFromDB(&repository.Plan{Projects: db.FromInt4PTR(limit)})
	m.plans.On(
		"Get",
		mock.Anything,
		planID,
		mock.Anything,
	).Return(q, nil).Once()
}

func Test_Instance_Create(t *testing.T) {
	t.Run("happy path no quota", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectDefaultTaskStatusSeeds(t, m, pid)
		m.write.ExpectCommit()

		created := testhelpers.WatchMetric(t, "bp_projects_projects_created_total")
		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
		})
		require.NoError(t, err)
		require.NotNil(t, p)
		created(1)
		assert.Equal(t, pid, p.ID())
		assert.Equal(t, "Plan", p.Name())
		assert.Equal(t, wsID, p.Workspace())
		assert.False(t, p.Private())
	})

	t.Run("names the default statuses in the given language", func(t *testing.T) {
		french, err := i18n.Get(repository.LocaleFrFR)
		require.NoError(t, err)
		require.NoError(t, french.Load(t.Context(), nil))

		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectNamedTaskStatusSeeds(t, m, pid, "En cours", "Fait")
		m.write.ExpectCommit()

		_, err = i.Create(t.Context(), projects.CreateParams{Name: "Plan", Workspace: wsID, Locale: french})
		require.NoError(t, err)
	})

	t.Run("private project forwards the flag", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, true, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, true, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectDefaultTaskStatusSeeds(t, m, pid)
		m.write.ExpectCommit()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
			Private:   true,
		})
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.True(t, p.Private())
	})

	t.Run("happy path with admin actor", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		actor := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, &actor)
		expectDefaultTaskStatusSeeds(t, m, pid)
		m.write.ExpectCommit()

		_, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
			Actor:     &actor,
		})
		require.NoError(t, err)
	})

	t.Run("happy path with quota under limit", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		planID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		now := time.Now().UTC()
		limit := int32(5)

		m.write.ExpectBegin()
		expectQuotaWorkspace(t, m, wsID, planID, &limit)
		m.write.ExpectQuery("-- name: CountProjectsInWorkspace").
			WithArgs(wsID).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(2)))
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectDefaultTaskStatusSeeds(t, m, pid)
		m.write.ExpectCommit()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
		})
		require.NoError(t, err)
		require.NotNil(t, p)
	})

	t.Run("quota reached", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		planID := types.NewIDV7Random()
		limit := int32(2)

		m.write.ExpectBegin()
		expectQuotaWorkspace(t, m, wsID, planID, &limit)
		m.write.ExpectQuery("-- name: CountProjectsInWorkspace").
			WithArgs(wsID).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(2)))
		m.write.ExpectRollback()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
		})
		require.ErrorIs(t, err, projects.ErrQuota)
		require.Nil(t, p)
	})

	t.Run("empty name", func(t *testing.T) {
		i, _ := getInstance(t)

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "",
			Workspace: types.NewIDV7Random(),
		})
		require.ErrorIs(t, err, projects.ErrInvalidName)
		require.Nil(t, p)
	})

	t.Run("name too long", func(t *testing.T) {
		i, _ := getInstance(t)
		long := make([]byte, projects.MaxNameLength+1)
		for j := range long {
			long[j] = 'a'
		}

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      string(long),
			Workspace: types.NewIDV7Random(),
		})
		require.ErrorIs(t, err, projects.ErrInvalidName)
		require.Nil(t, p)
	})

	t.Run("name already used in workspace", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
		})
		require.ErrorIs(t, err, projects.ErrUsedName)
		require.Nil(t, p)
	})

	t.Run("invalid workspace surfaces ErrInvalidWorkspace", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnError(testhelpers.FKViolationErr())
		m.write.ExpectRollback()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
		})
		require.ErrorIs(t, err, projects.ErrInvalidWorkspace)
		require.Nil(t, p)
	})
}

func Test_Instance_Create_WithInitialMembers(t *testing.T) {
	t.Run("admins and members are inserted with correct roles", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		adminA := types.NewIDV7Random()
		adminB := types.NewIDV7Random()
		memberA := types.NewIDV7Random()
		memberB := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		// Membership validation goes through workspaces.ActiveMembersIn.
		// Every requested user is reported as a workspace member, so the
		// create proceeds.
		expected := []types.IDV7{adminA, adminB, memberA, memberB}
		expectActiveMembersIn(t, m, wsID, expected, expected)
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectDefaultTaskStatusSeeds(t, m, pid)

		// Admins inserted first, in input order, with is_admin=true.
		// Members follow in input order with is_admin=false. The order
		// is enforced by `buildInitialMembers` so the SQL expectations
		// are deterministic. Each initial admin still produces TWO
		// broker events (member-added + admin-grant); regular members
		// produce only the member-added one. Activity recording is
		// skipped here because `actor == nil` for this test (system
		// flow) — see `recordMemberActivity` / `recordAdminActivity`.
		expectInsertUserProject(t, m, pid, adminA, true)
		expectBrokerProjectMember(t, m, pid, adminA, true)
		expectBrokerProjectAdmin(t, m, pid, adminA, true)
		expectInsertUserProject(t, m, pid, adminB, true)
		expectBrokerProjectMember(t, m, pid, adminB, true)
		expectBrokerProjectAdmin(t, m, pid, adminB, true)
		expectInsertUserProject(t, m, pid, memberA, false)
		expectBrokerProjectMember(t, m, pid, memberA, true)
		expectInsertUserProject(t, m, pid, memberB, false)
		expectBrokerProjectMember(t, m, pid, memberB, true)
		m.write.ExpectCommit()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
			Admins:    []types.IDV7{adminA, adminB},
			Members:   []types.IDV7{memberA, memberB},
		})
		require.NoError(t, err)
		require.NotNil(t, p)
	})

	t.Run("user listed in admins and members is treated as admin", func(t *testing.T) {
		// Same user appears in both lists. `buildInitialMembers` keeps
		// the admin role and de-dupes, so we should see exactly one
		// users_projects insert with is_admin=true.
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		pid := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectActiveMembersIn(t, m, wsID, []types.IDV7{userID}, []types.IDV7{userID})
		expectProjectSlugPick(m, wsID, "plan")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "description", "workspace", "created_at", "updated_at", "lucide_icon", "private", "slug", "milestones_enabled", "sprints_enabled", "sprint_start_day", "sprint_length_days", "sprint_begin_date", "current_sprint", "archived_at", "project_group", "statuses_from_group"}).
					AddRow(pid, "Plan", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "slug", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectDefaultTaskStatusSeeds(t, m, pid)
		// User listed in both Admins and Members → admin wins, so the
		// full admin pair (member-added + admin-grant) is emitted, not
		// just the member-added pair. nil actor → no activity rows.
		expectInsertUserProject(t, m, pid, userID, true)
		expectBrokerProjectMember(t, m, pid, userID, true)
		expectBrokerProjectAdmin(t, m, pid, userID, true)
		m.write.ExpectCommit()

		_, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
			Admins:    []types.IDV7{userID},
			Members:   []types.IDV7{userID},
		})
		require.NoError(t, err)
	})

	t.Run("non-workspace-member surfaces ErrInvalidUser before insert", func(t *testing.T) {
		// One of the requested admins isn't an active workspace member.
		// Validation must reject the create before the project row is
		// inserted, so we only stage the validation query and a
		// rollback.
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		insider := types.NewIDV7Random()
		outsider := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		// Insider is reported as an active workspace member; outsider
		// is omitted from the response, so validation flags them and
		// rolls back without inserting the project.
		expectActiveMembersIn(t, m,
			wsID,
			[]types.IDV7{insider, outsider},
			[]types.IDV7{insider},
		)
		m.write.ExpectRollback()

		p, err := i.Create(t.Context(), projects.CreateParams{
			Name:      "Plan",
			Workspace: wsID,
			Admins:    []types.IDV7{insider},
			Members:   []types.IDV7{outsider},
		})
		require.ErrorIs(t, err, projects.ErrInvalidUser)
		require.ErrorContains(t, err, outsider.String())
		require.Nil(t, p)
	})
}

// expectActiveMembersIn stages the workspaces.Handler.ActiveMembersIn
// call performed by `validateInitialMembers`. `requested` is the input
// list (set-equality, since slice order depends on map iteration in
// `buildInitialMembers`); `present` is the subset reported back by the
// handler — usually equal to `requested` for the happy path, or a
// strict subset when the test wants validation to flag missing users.
func expectActiveMembersIn(t testing.TB, m mocks, wsID types.IDV7, requested, present []types.IDV7) {
	t.Helper()
	m.workspaces.On(
		"ActiveMembersIn",
		mock.Anything,
		wsID,
		mock.MatchedBy(func(got []types.IDV7) bool {
			if len(got) != len(requested) {
				return false
			}
			seen := make(map[types.IDV7]bool, len(got))
			for _, u := range got {
				seen[u] = true
			}
			for _, u := range requested {
				if !seen[u] {
					return false
				}
			}
			return true
		}),
		mock.Anything,
	).Return(present, nil).Once()
}

// expectInsertUserProject stages the users_projects INSERT for an
// initial member and returns a single row. The handler doesn't read
// the row beyond Scan succeeding.
func expectInsertUserProject(t testing.TB, m mocks, project, user types.IDV7, isAdmin bool) {
	t.Helper()
	m.write.ExpectQuery("-- name: InsertUserProject").
		WithArgs(user, project, isAdmin).
		WillReturnRows(
			m.write.NewRows([]string{"user", "project", "added_on", "is_admin"}).
				AddRow(user, project, time.Now().UTC(), isAdmin),
		)
}

func expectBrokerProjectCreated(t testing.TB, m mocks, pid, wsID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		mock.Anything,
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.ProjectCreated) bool {
			return msg.ProjectID == pid && msg.WorkspaceID == wsID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogProjectCreated(t testing.TB, m mocks, pid types.IDV7, actor *types.IDV7) {
	t.Helper()
	m.adminLogs.On("Create",
		mock.Anything,
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionCreate ||
				p.SubjectType != repository.AdminLogSubjectTypeProject ||
				p.SubjectID != pid.String() {
				return false
			}
			if actor == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *actor
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}

// expectProjectSlugPick stages the workspace lock and the lookup of the
// project slugs already taken for `base`, run before a project insert.
func expectProjectSlugPick(m mocks, wsID types.IDV7, base string, taken ...string) {
	m.write.ExpectExec("-- name: LockWorkspaceProjects").
		WithArgs(wsID).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	rows := m.write.NewRows([]string{"slug"})
	for _, t := range taken {
		rows.AddRow(t)
	}
	m.write.ExpectQuery("-- name: SelectProjectSlugsLike").WithArgs(wsID, base).WillReturnRows(rows)
}
