package projects_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// moveFixture is a project in group Alpha that moves to group Beta, with
// `direct` its own admin, `a1` a member through Alpha, `x` an admin
// through Alpha and a member of Beta, and `b1` an admin of Beta.
type moveFixture struct {
	ws, pid, alpha, beta types.IDV7
	direct, a1, x, b1    types.IDV7
	actor                types.IDV7
	// inherits tells the project uses its group's statuses.
	inherits bool
}

func newMoveFixture() moveFixture {
	return moveFixture{
		ws: types.NewIDV7Random(), pid: types.NewIDV7Random(),
		alpha: types.NewIDV7Random(), beta: types.NewIDV7Random(),
		direct: types.NewIDV7Random(), a1: types.NewIDV7Random(),
		x: types.NewIDV7Random(), b1: types.NewIDV7Random(),
		actor: types.NewIDV7Random(),
	}
}

// expectLockMove stages the locks of the move of the project from `from`
// (none when nil); `found` are the groups the lock finds, with their names.
func (f moveFixture) expectLockMove(m mocks, from *types.IDV7, archived bool, ids []types.IDV7, found ...string) {
	archivedAt := pgtype.Timestamptz{}
	if archived {
		archivedAt = db.FromTime(time.Now())
	}
	m.write.ExpectQuery("-- name: LockProjectForMove").WithArgs(f.pid).
		WillReturnRows(m.write.NewRows([]string{"id", "workspace", "project_group", "archived_at", "statuses_from_group"}).
			AddRow(f.pid, f.ws, types.NewNullIDV7FromIDV7(from), archivedAt, f.inherits))
	if len(ids) == 0 {
		return
	}
	rows := m.write.NewRows([]string{"id", "name"})
	for k, name := range found {
		rows.AddRow(ids[k], name)
	}
	m.write.ExpectQuery("-- name: LockProjectGroups").WithArgs(ids, f.ws).WillReturnRows(rows)
}

// expectRights stages the read of the project's rights in `group`.
func (f moveFixture) expectRights(m mocks, group types.IDV7, rights map[types.IDV7]bool) {
	rows := m.write.NewRows([]string{"user", "is_admin"})
	for _, user := range sortedIDs(mapKeys(rights)) {
		rows.AddRow(user, rights[user])
	}
	m.write.ExpectQuery("-- name: SelectProjectRightsInGroup").
		WithArgs(f.pid, types.NewNullIDV7FromIDV7(&group)).WillReturnRows(rows)
}

// expectMoveReads stages the reads of the move from Alpha to Beta, up to
// its preview.
func (f moveFixture) expectMoveReads(m mocks) {
	f.expectRights(m, f.alpha, map[types.IDV7]bool{f.direct: true, f.a1: false, f.x: true})
	f.expectRights(m, f.beta, map[types.IDV7]bool{f.direct: true, f.b1: true, f.x: false})
	rows := m.write.NewRows(projectMemberColumns)
	for _, user := range []types.IDV7{f.a1, f.b1, f.x} {
		projectMemberRow{UserID: user, Email: user.String() + "@example.com", Active: true}.addRow(rows, 3)
	}
	m.write.ExpectQuery("-- name: SelectWorkspaceMembersAsProjectMembers").
		WithArgs(f.ws, sortedIDs([]types.IDV7{f.a1, f.b1, f.x})).WillReturnRows(rows)
}

// expectPlanLabels stages the plan of the project's labels in a move from
// `from` to `to`, its boards having no label filter.
func expectPlanLabels(m mocks, project types.IDV7, from, to *types.IDV7, plan *labels.GroupMove) {
	m.write.ExpectQuery("-- name: SelectProjectBoardsLabels").WithArgs(project).
		WillReturnRows(m.write.NewRows([]string{"id", "labels"}))
	m.labels.On("PlanGroupMove", mock.Anything, project, from, to, [][]types.IDV7{}, mock.Anything).
		Return(plan, nil).Once()
}

// expectPlanReplace stages the preview of a change of set of the
// project's statuses: its statuses `names`, `tasks` tasks to reset, and
// `boards` naming statuses.
func expectPlanReplace(m mocks, project types.IDV7, names []string, tasks int64, boards ...projects.BoardRef) {
	now := time.Now().UTC()
	rows := m.write.NewRows(taskStatusColumns)
	for _, name := range names {
		rows.AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&project), name, []types.IDV7{}, true,
			pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false)
	}
	m.write.ExpectQuery("-- name: SelectTaskStatuses").WithArgs(project).WillReturnRows(rows)
	m.write.ExpectQuery("-- name: CountProjectTasksToReset").WithArgs(project).
		WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(tasks))
	boardRows := m.write.NewRows([]string{"id", "name"})
	for _, b := range boards {
		boardRows.AddRow(b.ID, b.Name)
	}
	m.write.ExpectQuery("-- name: CountProjectBoardsWithStatuses").WithArgs(project).WillReturnRows(boardRows)
}

// expectApplyReplace stages a change of set of the project's statuses:
// `tasks` go back to todo, `boards` show every status, its `names` go.
func expectApplyReplace(m mocks, project types.IDV7, tasks []types.IDV7, boards []projects.BoardRef, names []string) {
	taskRows := m.write.NewRows([]string{"id"})
	for _, task := range tasks {
		taskRows.AddRow(task)
	}
	m.write.ExpectQuery("-- name: ResetProjectTaskStatuses").WithArgs(project).WillReturnRows(taskRows)
	boardRows := m.write.NewRows([]string{"id", "name"})
	for _, b := range boards {
		boardRows.AddRow(b.ID, b.Name)
	}
	m.write.ExpectQuery("-- name: ResetProjectBoardStatuses").WithArgs(project).WillReturnRows(boardRows)
	nameRows := m.write.NewRows([]string{"name"})
	for _, name := range names {
		nameRows.AddRow(name)
	}
	m.write.ExpectQuery("-- name: DeleteProjectTaskStatuses").WithArgs(project).WillReturnRows(nameRows)
	expectStatusesAnnounced(m, project, tasks)
}

// expectStatusesAnnounced expects a TaskUpdated for each task whose
// status changed, and the project's statuses.changed live event.
func expectStatusesAnnounced(m mocks, project types.IDV7, tasks []types.IDV7) {
	for _, task := range tasks {
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(msg *messages.TaskUpdated) bool {
			return msg.TaskID == task && msg.ProjectID == project
		}), mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
	}
	expectProjectEvent(m, project, projects.EventStatusesChanged, nil)
}

// expectGroupActivity expects the `project_group` activity of `project`
// about `group`, with `details`.
func expectGroupActivity(m mocks, actor, project, group types.IDV7, details string) {
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, project, repository.ProjectActivitySubjectProjectGroup, group,
			repository.ProjectActivityActionUpdate, db.FromString(details), types.NullIDV7{}, pgtype.Text{},
			types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
		WillReturnRows(m.write.NewRows([]string{
			"id", "user", "project", "subject", "subject_id", "action", "created_at", "details", "via_app",
			"via_app_name", "parent", "thread", "previous_milestone", "previous_milestone_name", "previous_sprint",
			"status_from", "status_from_name", "status_to", "status_to_name",
		}).AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), project,
			repository.ProjectActivitySubjectProjectGroup, group, repository.ProjectActivityActionUpdate,
			time.Now().UTC(), db.FromString(details), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{},
			types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{},
			types.NullIDV7{}, pgtype.Text{}))
}

func sortedIDs(ids []types.IDV7) []types.IDV7 {
	slices.SortFunc(ids, func(a, b types.IDV7) int { return strings.Compare(a.String(), b.String()) })
	return ids
}

func mapKeys(m map[types.IDV7]bool) []types.IDV7 {
	keys := make([]types.IDV7, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func memberIDs(list []projects.ProjectMember) []types.IDV7 {
	ids := make([]types.IDV7, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.UserID)
	}
	return ids
}

func Test_Instance_MoveToGroup(t *testing.T) {
	wsAdmin := func(f moveFixture) projects.Actor {
		return projects.Actor{User: f.actor, Workspace: projects.Admin(true)}
	}

	t.Run("a dry run previews the members the move changes, and changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha", "Beta")
		f.expectMoveReads(m)
		expectPlanLabels(m, f.pid, &f.alpha, &f.beta, &labels.GroupMove{Project: f.pid})
		expectPlanReplace(m, f.pid, nil, 0)
		m.write.ExpectRollback()

		preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{
			Group: &f.beta, Actor: wsAdmin(f), DryRun: true,
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{f.b1}, memberIDs(preview.MembersGained))
		assert.True(t, preview.MembersGained[0].IsAdmin, "joins as admin")
		assert.Equal(t, []types.IDV7{f.a1}, memberIDs(preview.MembersLost))
		assert.Empty(t, preview.AdminsGained)
		assert.Equal(t, []types.IDV7{f.x}, memberIDs(preview.AdminsLost))
		assert.False(t, preview.SelfLosesAccess)
		assert.False(t, preview.SelfLosesAdmin)
	})

	t.Run("moves the project, publishes and records it, then clears the caches", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha", "Beta")
		f.expectMoveReads(m)
		// A board filters on Alpha's category "area", copied into the
		// project.
		area, areaCopy := types.NewIDV7Random(), types.NewIDV7Random()
		board := types.NewIDV7Random()
		filter, err := json.Marshal(&labels.Filter{Category: area, Kind: labels.KindSet})
		require.NoError(t, err)
		copied, err := json.Marshal(&labels.Filter{Category: areaCopy, Kind: labels.KindSet})
		require.NoError(t, err)
		m.write.ExpectQuery("-- name: SelectProjectBoardsLabels").WithArgs(f.pid).
			WillReturnRows(m.write.NewRows([]string{"id", "labels"}).AddRow(board, filter))
		// Its statuses go for Beta's: a task in one back to todo, the board
		// naming one shows them all.
		task := types.NewIDV7Random()
		kanban := projects.BoardRef{ID: board, Name: "Kanban"}
		expectPlanReplace(m, f.pid, []string{"Doing"}, 1, kanban)
		plan := &labels.GroupMove{
			Project: f.pid, From: &f.alpha, To: &f.beta,
			Categories: []labels.CategoryMove{{Category: labels.Category{ID: area, Name: "area"}, Boards: 1}},
		}
		m.labels.On("PlanGroupMove", mock.Anything, f.pid, &f.alpha, &f.beta, [][]types.IDV7{{area}}, mock.Anything).
			Return(plan, nil).Once()
		m.labels.On("ApplyGroupMove", mock.Anything, plan, mock.Anything).
			Return(map[types.IDV7]types.IDV7{area: areaCopy}, nil).Once()
		m.write.ExpectExec("-- name: UpdateProjectBoardLabels").WithArgs(copied, board).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectExec("-- name: RemapProjectLabelActivities").
			WithArgs(f.pid, []types.IDV7{area}, []types.IDV7{areaCopy}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectApplyReplace(m, f.pid, []types.IDV7{task}, []projects.BoardRef{kanban}, []string{"Doing"})
		m.write.ExpectExec("-- name: SetProjectGroupOfProject").
			WithArgs(types.NewNullIDV7FromIDV7(&f.beta), f.pid).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectReleaseMemberBoards(m, f.pid, f.a1)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(msg *messages.ProjectUpdated) bool {
			return msg.ProjectID == f.pid
		}), mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
		m.live.On("Publish", mock.Anything, mock.Anything, mock.MatchedBy(func(e projectevents.Event) bool {
			return e.Project == f.pid && e.Type == projects.EventProjectMoved &&
				slices.Equal(e.Also, []types.IDV7{f.a1})
		})).Return(nil).Once()
		expectProjectEvent(m, f.pid, projects.EventLabelsChanged, nil)
		expectAccessChanged(m, f.ws, f.b1, []types.IDV7{f.pid}, nil)
		expectAccessChanged(m, f.ws, f.a1, nil, []types.IDV7{f.pid})
		expectGroupActivity(m, f.actor, f.pid, f.beta, `{"from":{"id":"`+f.alpha.String()+`","name":"Alpha"},`+
			`"to":{"id":"`+f.beta.String()+`","name":"Beta"},"labels":{"matched":[],"copied":["area"]},`+
			`"statuses":{"kind":"replaced","removed":["Doing"],"tasks_reset":1,"boards_reset":1}}`)
		expectAdminLogProject(t, m, f.pid, repository.AdminLogActionUpdate, &f.actor)
		m.write.ExpectCommit()
		// Everyone's projects list names the project's group.
		expectAccessCacheDeletes(m, f.ws, sortedIDs([]types.IDV7{f.direct, f.a1, f.x, f.b1}), []types.IDV7{f.pid})

		preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Group: &f.beta, Actor: wsAdmin(f)})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{f.a1}, memberIDs(preview.MembersLost))
		assert.Equal(t, plan.Categories, preview.Categories)
		assert.Equal(t, &projects.StatusesChange{
			Kind: projects.StatusesReplaced, Removed: []string{"Doing"}, TasksReset: 1,
			BoardsReset: []projects.BoardRef{kanban},
		}, preview.Statuses)
	})

	t.Run("leaving for no group while inheriting copies the group's statuses", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		f.inherits = true
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		f.expectRights(m, f.alpha, map[types.IDV7]bool{})
		m.write.ExpectQuery("-- name: SelectProjectRightsInGroup").WithArgs(f.pid, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows([]string{"user", "is_admin"}))
		expectPlanLabels(m, f.pid, &f.alpha, nil, &labels.GroupMove{Project: f.pid})
		m.write.ExpectRollback()

		preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Actor: wsAdmin(f), DryRun: true})
		require.NoError(t, err)
		assert.Equal(t, &projects.StatusesChange{Kind: projects.StatusesCopied}, preview.Statuses)
	})

	t.Run("leaving for no group with statuses of its own leaves them", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		f.expectRights(m, f.alpha, map[types.IDV7]bool{})
		m.write.ExpectQuery("-- name: SelectProjectRightsInGroup").WithArgs(f.pid, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows([]string{"user", "is_admin"}))
		expectPlanLabels(m, f.pid, &f.alpha, nil, &labels.GroupMove{Project: f.pid})
		m.write.ExpectRollback()

		preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Actor: wsAdmin(f), DryRun: true})
		require.NoError(t, err)
		assert.Nil(t, preview.Statuses)
	})

	t.Run("label conflicts refuse the move, and a dry run lists them", func(t *testing.T) {
		conflicts := []labels.Conflict{{Code: labels.ConflictCategoryName, Names: []string{"Area"}}}
		for _, dryRun := range []bool{true, false} {
			i, m := getInstance(t)
			f := newMoveFixture()
			m.write.ExpectBegin()
			f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha", "Beta")
			f.expectMoveReads(m)
			expectPlanLabels(m, f.pid, &f.alpha, &f.beta, &labels.GroupMove{Project: f.pid, Conflicts: conflicts})
			expectPlanReplace(m, f.pid, nil, 0)
			m.write.ExpectRollback()

			preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{
				Group: &f.beta, Actor: wsAdmin(f), DryRun: dryRun,
			})
			if dryRun {
				require.NoError(t, err)
				assert.Equal(t, conflicts, preview.Conflicts)
				continue
			}
			require.ErrorIs(t, err, projects.ErrMoveConflicts)
			var target *projects.MoveConflictsError
			require.ErrorAs(t, err, &target)
			assert.Equal(t, conflicts, target.Conflicts)
		}
	})

	t.Run("the caller's own losses", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		f.actor = f.x // admin through Alpha, a member of Beta
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha", "Beta")
		f.expectMoveReads(m)
		expectPlanLabels(m, f.pid, &f.alpha, &f.beta, &labels.GroupMove{Project: f.pid})
		expectPlanReplace(m, f.pid, nil, 0)
		m.write.ExpectRollback()

		preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{
			Group: &f.beta, Actor: wsAdmin(f), DryRun: true,
		})
		require.NoError(t, err)
		assert.False(t, preview.SelfLosesAccess)
		assert.True(t, preview.SelfLosesAdmin)
	})

	t.Run("moving a project to its own group changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		m.write.ExpectRollback()

		preview, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Group: &f.alpha, Actor: wsAdmin(f)})
		require.NoError(t, err)
		assert.Equal(t, &projects.MovePreview{}, preview)
	})

	t.Run("a target group missing or of another workspace", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha")
		m.write.ExpectRollback()

		_, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Group: &f.beta, Actor: wsAdmin(f)})
		require.ErrorIs(t, err, projects.ErrNoSuchGroup)
	})

	t.Run("a missing project", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockProjectForMove").WithArgs(f.pid).WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Actor: wsAdmin(f)})
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})

	t.Run("an archived project does not move", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, nil, true, []types.IDV7{f.beta}, "Beta")
		m.write.ExpectRollback()

		_, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{Group: &f.beta, Actor: wsAdmin(f)})
		require.ErrorIs(t, err, projects.ErrProjectArchived)
	})

	t.Run("the mover must be an admin of the project", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, nil, false, []types.IDV7{f.beta}, "Beta")
		expectMembership(m.write, f.pid, f.actor, &projects.Membership{Direct: true})
		m.write.ExpectRollback()

		_, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{
			Group: &f.beta, Actor: projects.Actor{User: f.actor, Workspace: projects.Admin(false)},
		})
		require.ErrorIs(t, err, projects.ErrNotProjectAdmin)
	})

	t.Run("the mover must be an admin of its group and of the target group", func(t *testing.T) {
		for _, alphaAdmin := range []bool{false, true} {
			i, m := getInstance(t)
			f := newMoveFixture()
			m.write.ExpectBegin()
			f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha", "Beta")
			expectMembership(m.write, f.pid, f.actor, &projects.Membership{Direct: true, DirectAdmin: true})
			if alphaAdmin {
				expectGroupRole(m.write, f.alpha, f.actor, projects.GroupRoleAdmin)
				expectGroupRole(m.write, f.beta, f.actor, projects.GroupRoleMember)
			} else {
				expectGroupRole(m.write, f.alpha, f.actor, projects.GroupRoleMember)
			}
			m.write.ExpectRollback()

			_, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{
				Group: &f.beta, Actor: projects.Actor{User: f.actor, Workspace: projects.Admin(false)},
			})
			require.ErrorIs(t, err, projects.ErrNotGroupAdmin)
		}
	})

	t.Run("an admin of the project and of both groups moves it", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha, f.beta}, "Alpha", "Beta")
		expectMembership(m.write, f.pid, f.actor, &projects.Membership{GroupMember: true, GroupAdmin: true})
		expectGroupRole(m.write, f.alpha, f.actor, projects.GroupRoleAdmin)
		expectGroupRole(m.write, f.beta, f.actor, projects.GroupRoleAdmin)
		f.expectMoveReads(m)
		expectPlanLabels(m, f.pid, &f.alpha, &f.beta, &labels.GroupMove{Project: f.pid})
		expectPlanReplace(m, f.pid, nil, 0)
		m.write.ExpectRollback()

		_, err := i.MoveToGroup(t.Context(), f.pid, projects.MoveParams{
			Group: &f.beta, Actor: projects.Actor{User: f.actor, Workspace: projects.Admin(false)}, DryRun: true,
		})
		require.NoError(t, err)
	})
}
