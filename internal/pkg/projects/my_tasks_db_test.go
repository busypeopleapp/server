package projects_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// tasksSeed seeds projects and tasks in a real database transaction.
type tasksSeed struct {
	t      *testing.T
	tx     pgx.Tx
	ws     types.IDV7
	number int64
}

func newTasksSeed(t *testing.T, tx pgx.Tx) *tasksSeed {
	t.Helper()
	s := &tasksSeed{t: t, tx: tx, ws: types.NewIDV7Random()}
	s.exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Tasks', $2)`, s.ws, s.ws.String())
	return s
}

func (s *tasksSeed) exec(sql string, args ...any) {
	s.t.Helper()
	_, err := s.tx.Exec(context.Background(), sql, args...)
	require.NoError(s.t, err, sql)
}

// user creates an active workspace member.
func (s *tasksSeed) user() types.IDV7 {
	id := types.NewIDV7Random()
	s.exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		id, id.String()+"@tasks.test")
	s.exec(`INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`, id, s.ws)
	return id
}

// project creates a project with these members; sprints on with a
// current sprint when `sprint` is above 0.
func (s *tasksSeed) project(name string, sprint int32, archived bool, members ...types.IDV7) types.IDV7 {
	id := types.NewIDV7Random()
	var archivedAt *time.Time
	if archived {
		archivedAt = new(time.Now())
	}
	s.exec(`INSERT INTO projects (id, name, workspace, slug, sprints_enabled, current_sprint, archived_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, name, s.ws, id.String(), sprint > 0, max(sprint, 1), archivedAt)
	for _, m := range members {
		s.exec(`INSERT INTO users_projects ("user", project) VALUES ($1, $2)`, m, id)
	}
	return id
}

// task is a task to seed.
type seedTask struct {
	name      string
	project   types.IDV7
	assignee  types.IDV7
	due       *time.Time
	sprint    int32
	position  int32
	completed bool
	archived  bool
	// parent makes it a sub-task of that task.
	parent types.IDV7
}

// task seeds a task; returns its id.
func (s *tasksSeed) task(t seedTask) types.IDV7 {
	s.number++
	var sprint *int32
	if t.sprint > 0 {
		sprint = &t.sprint
	}
	var assignee types.NullIDV7
	if t.assignee != (types.IDV7{}) {
		assignee = types.NewNullIDV7FromIDV7(&t.assignee)
	}
	var completed, archived *time.Time
	if t.completed {
		completed = new(time.Now())
	}
	if t.archived {
		archived = new(time.Now())
	}
	var parent types.NullIDV7
	if t.parent != (types.IDV7{}) {
		parent = types.NewNullIDV7FromIDV7(&t.parent)
	}
	id := types.NewIDV7Random()
	s.exec(`INSERT INTO tasks (id, project, workspace, number, name, assignee, due_date, sprint, position,
		completed_at, archived_at, parent_task) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		id, t.project, s.ws, s.number, t.name, assignee, t.due, sprint, t.position,
		completed, archived, parent)
	return id
}

func Test_Instance_MyTasks_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261201160000_add_tasks_assignee_open_index.sql")
	s := newTasksSeed(t, tx)
	me, other := s.user(), s.user()
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	// Today in Paris starts at 23:00 UTC the day before.
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, paris)
	at := func(day, hour, minute int) *time.Time {
		return new(time.Date(2026, 12, 10+day, hour, minute, 0, 0, paris))
	}

	sprinted := s.project("Sprinted", 3, false, me, other)
	plain := s.project("Plain", 0, false, me)
	archived := s.project("Archived", 0, true, me)
	left := s.project("Left", 0, false, other) // I am not a member any more.

	s.task(seedTask{name: "later", project: plain, assignee: me, due: at(3, 9, 0)})
	s.task(seedTask{name: "overdue late", project: plain, assignee: me, due: at(-1, 23, 30)})
	s.task(seedTask{name: "today early", project: sprinted, assignee: me, due: at(0, 0, 30), sprint: 3})
	s.task(seedTask{name: "overdue old", project: sprinted, assignee: me, due: at(-5, 12, 0)})
	s.task(seedTask{name: "no due, other sprint", project: sprinted, assignee: me, sprint: 2, position: 0})
	s.task(seedTask{name: "no due, current sprint 2", project: sprinted, assignee: me, sprint: 3, position: 2})
	s.task(seedTask{name: "no due, current sprint 1", project: sprinted, assignee: me, sprint: 3, position: 1})
	s.task(seedTask{name: "no due, plain", project: plain, assignee: me, position: 0})
	// Left out.
	s.task(seedTask{name: "someone else's", project: sprinted, assignee: other, due: at(0, 9, 0)})
	s.task(seedTask{name: "completed", project: plain, assignee: me, due: at(0, 9, 0), completed: true})
	s.task(seedTask{name: "archived", project: plain, assignee: me, due: at(0, 9, 0), archived: true})
	s.task(seedTask{name: "archived project", project: archived, assignee: me, due: at(0, 9, 0)})
	s.task(seedTask{name: "project I left", project: left, assignee: me, due: at(0, 9, 0)})

	i, _ := getInstance(t)
	list := func(t *testing.T, p projects.MyTasksParams) ([]string, int64) {
		t.Helper()
		p.Workspace, p.User = s.ws, me
		if p.Limit == 0 {
			p.Limit = 50
		}
		tasks, total, errList := i.MyTasks(t.Context(), p, tx)
		require.NoError(t, errList)
		names := make([]string, 0, len(tasks))
		for _, task := range tasks {
			names = append(names, task.Name)
			assert.NotEmpty(t, task.Project.Name)
		}
		return names, total
	}

	t.Run("only my open tasks, overdue first, then today, later, then current sprint by position", func(t *testing.T) {
		names, total := list(t, projects.MyTasksParams{})
		assert.Equal(t, []string{
			"overdue old", "overdue late", "today early", "later",
			"no due, current sprint 1", "no due, current sprint 2", "no due, other sprint", "no due, plain",
		}, names)
		assert.Equal(t, int64(8), total)
	})

	t.Run("the overdue and today boundary is the caller's midnight", func(t *testing.T) {
		start, end := today, today.AddDate(0, 0, 1)
		counts, errCount := i.MyDueTasks(t.Context(), s.ws, me, start, end, tx)
		require.NoError(t, errCount)
		// 23:30 yesterday in Paris is overdue; 00:30 today (23:30 UTC) is today.
		assert.Equal(t, projects.DueTasks{Overdue: 2, DueToday: 1}, counts)
	})

	t.Run("due before, and the current sprint", func(t *testing.T) {
		names, _ := list(t, projects.MyTasksParams{DueBefore: at(0, 0, 0)})
		assert.Equal(t, []string{"overdue old", "overdue late"}, names)
		names, _ = list(t, projects.MyTasksParams{CurrentSprint: true})
		assert.Equal(t, []string{"today early", "no due, current sprint 1", "no due, current sprint 2"}, names)
	})

	t.Run("pages keep the total", func(t *testing.T) {
		names, total := list(t, projects.MyTasksParams{Limit: 3, Offset: 3})
		assert.Equal(t, []string{"later", "no due, current sprint 1", "no due, current sprint 2"}, names)
		assert.Equal(t, int64(8), total)
	})
}
