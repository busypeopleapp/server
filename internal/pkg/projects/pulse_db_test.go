package projects_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Pulse_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	me, other := s.user(), s.user()
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	// The week: Monday 7 December 2026, midnight in Paris (23:00 UTC on Sunday).
	weekStart := time.Date(2026, 12, 7, 0, 0, 0, 0, paris)
	weekEnd := weekStart.AddDate(0, 0, 7)

	web := s.project("Web", 3, false, me)
	ops := s.project("Ops", 0, false, me)
	s.project("Archived", 0, true, me)
	s.project("Theirs", 0, false, other)
	s.exec(`UPDATE projects SET sprint_start_day = 1, sprint_length_days = 14, sprint_begin_date = '2026-11-02',
		updated_at = '2026-01-01' WHERE id = $1`, web)
	s.exec(`UPDATE projects SET updated_at = '2026-01-01' WHERE id = $1`, ops)
	// Ops is the most recently active.
	s.exec(`INSERT INTO projects_activities ("user", project, subject, subject_id, action, created_at)
		VALUES ($1, $2, 'task', $2, 'create', NOW())`, me, ops)

	done := func(name string, project types.IDV7, at time.Time, sprint int32) {
		s.task(seedTask{name: name, project: project, sprint: sprint})
		s.exec(`UPDATE tasks SET completed_at = $1 WHERE name = $2`, at, name)
	}
	done("before the week", web, weekStart.Add(-time.Minute), 3) // Sunday 23:59 in Paris
	done("first minute", web, weekStart, 3)
	done("last minute", ops, weekEnd.Add(-time.Minute), 0)
	done("next week", ops, weekEnd, 0)
	s.task(seedTask{name: "open in sprint", project: web, sprint: 3})
	s.task(seedTask{name: "open", project: ops})
	s.task(seedTask{name: "archived in sprint", project: web, sprint: 3, archived: true})

	i, _ := getInstance(t)
	got, err := i.Pulse(t.Context(), s.ws, me, weekStart, weekEnd, 10, tx)
	require.NoError(t, err)
	assert.Equal(t, int64(2), got.OpenTasks)
	assert.Equal(t, int64(2), got.DoneThisWeek, "Paris' Monday midnight to the next")
	require.Len(t, got.Projects, 2, "archived and others' projects left out")
	assert.Equal(t, "Ops", got.Projects[0].Name, "most recently active first")
	assert.Nil(t, got.Projects[0].Sprint)

	// As the project and sprint routes count them.
	q := repository.New(tx)
	sprints, err := q.CountSprintTasks(
		t.Context(),
		&repository.CountSprintTasksParams{Project: web, Sprints: []int32{3}},
	)
	require.NoError(t, err)
	require.Len(t, sprints, 1)
	sprint := got.Projects[1].Sprint
	require.NotNil(t, sprint)
	assert.Equal(t, int32(3), sprint.Number)
	assert.Equal(t, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), sprint.StartDate)
	assert.Equal(t, sprints[0].TasksCount, sprint.TasksCount)
	assert.Equal(t, sprints[0].DoneTasksCount, sprint.DoneTasksCount)
	project, err := q.SelectProjectByID(t.Context(), web)
	require.NoError(t, err)
	assert.Equal(t, project.OpenedTasksCount, got.Projects[1].OpenTasks)

	t.Run("at most the projects asked", func(t *testing.T) {
		one, errOne := i.Pulse(t.Context(), s.ws, me, weekStart, weekEnd, 1, tx)
		require.NoError(t, errOne)
		require.Len(t, one.Projects, 1)
		assert.Equal(t, int64(2), one.OpenTasks, "the totals still count every project")
	})
}
