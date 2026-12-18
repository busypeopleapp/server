package projects_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_SubTaskCounts_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	me := s.user()
	p := s.project("Release", 0, false, me)
	parent := s.task(seedTask{name: "Ship release 0.4", project: p})
	open := s.task(seedTask{name: "Write the notes", project: p, parent: parent, assignee: me})
	s.task(seedTask{name: "Tag", project: p, parent: parent, completed: true})
	// Archived sub-tasks count in neither count.
	s.task(seedTask{name: "Dropped", project: p, parent: parent, archived: true})
	s.task(seedTask{name: "Dropped once done", project: p, parent: parent, completed: true, archived: true})

	i, _ := getInstance(t)

	t.Run("reads count the sub-tasks not archived, and the completed ones", func(t *testing.T) {
		got, err := i.GetTask(t.Context(), parent, tx)
		require.NoError(t, err)
		assert.Equal(t, int64(2), got.SubTasksCount)
		assert.Equal(t, int64(1), got.SubTasksDoneCount)

		list, _, err := i.ListTasks(
			t.Context(),
			projects.ListTasksParams{Project: p, TopLevelOnly: true, Limit: 10},
			tx,
		)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, int64(2), list[0].SubTasksCount)
		assert.Equal(t, int64(1), list[0].SubTasksDoneCount)
	})

	t.Run("the family of a task, read now", func(t *testing.T) {
		got, family, err := i.TaskFamily(t.Context(), projects.Task{ID: parent, Project: p}, tx)
		require.NoError(t, err)
		assert.Nil(t, family)
		assert.Equal(t, int64(2), got.SubTasksCount)
		assert.Equal(t, int64(1), got.SubTasksDoneCount)

		sub, err := i.GetTask(t.Context(), open, tx)
		require.NoError(t, err)
		_, family, err = i.TaskFamily(t.Context(), sub, tx)
		require.NoError(t, err)
		require.NotNil(t, family)
		assert.Equal(t, projects.TaskParent{
			ID: parent, Number: 1, Name: "Ship release 0.4", SubTasksCount: 2, SubTasksDoneCount: 1,
		}, *family)
	})

	t.Run("my tasks name the parent of a sub-task", func(t *testing.T) {
		tasks, _, err := i.MyTasks(t.Context(), projects.MyTasksParams{Workspace: s.ws, User: me, Limit: 10}, tx)
		require.NoError(t, err)
		require.Len(t, tasks, 1)
		assert.Equal(t, open, tasks[0].ID)
		require.NotNil(t, tasks[0].Parent)
		assert.Equal(t, projects.TaskParent{
			ID: parent, Number: 1, Name: "Ship release 0.4", SubTasksCount: 2, SubTasksDoneCount: 1,
		}, *tasks[0].Parent)
	})
}

func Test_Instance_SubTaskCascade_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	me := s.user()
	p := s.project("Release", 0, false, me)
	parent := s.task(seedTask{name: "Ship release 0.4", project: p})
	open := s.task(seedTask{name: "Write the notes", project: p, parent: parent, assignee: me})
	done := s.task(seedTask{name: "Tag", project: p, parent: parent, completed: true})
	before := s.task(seedTask{name: "Dropped before", project: p, parent: parent, archived: true})

	i, m := getInstance(t)
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Maybe()
	archivedAt := func(id types.IDV7) *time.Time {
		t.Helper()
		got, err := i.GetTask(t.Context(), id, tx)
		require.NoError(t, err)
		return got.ArchivedAt
	}

	t.Run("archiving a task archives its sub-tasks, completed ones included, at its time", func(t *testing.T) {
		_, err := i.SetTaskArchived(t.Context(), parent, true, nil, tx)
		require.NoError(t, err)
		at := archivedAt(parent)
		require.NotNil(t, at)
		assert.Equal(t, at, archivedAt(open))
		assert.Equal(t, at, archivedAt(done))
		assert.NotEqual(t, at, archivedAt(before), "one archived before keeps its time")

		mine, _, err := i.MyTasks(t.Context(), projects.MyTasksParams{Workspace: s.ws, User: me, Limit: 10}, tx)
		require.NoError(t, err)
		assert.Empty(t, mine)
	})

	t.Run("unarchiving it brings back only those archived with it", func(t *testing.T) {
		_, err := i.SetTaskArchived(t.Context(), parent, false, nil, tx)
		require.NoError(t, err)
		assert.Nil(t, archivedAt(parent))
		assert.Nil(t, archivedAt(open))
		assert.Nil(t, archivedAt(done))
		assert.NotNil(t, archivedAt(before), "archived on its own, it stays archived")
	})

	t.Run("completing it with its sub-tasks completes the open ones", func(t *testing.T) {
		_, err := i.CompleteTaskWithSubTasks(t.Context(), parent, nil, tx)
		require.NoError(t, err)
		got, err := i.GetTask(t.Context(), open, tx)
		require.NoError(t, err)
		assert.NotNil(t, got.CompletedAt)
		got, err = i.GetTask(t.Context(), parent, tx)
		require.NoError(t, err)
		assert.Equal(t, int64(2), got.SubTasksCount)
		assert.Equal(t, int64(2), got.SubTasksDoneCount)
		got, err = i.GetTask(t.Context(), before, tx)
		require.NoError(t, err)
		assert.Nil(t, got.CompletedAt, "an archived one is left as it is")
	})
}

func Test_Instance_MyTasks_ArchivedParent_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	me := s.user()
	p := s.project("Release", 0, false, me)
	// Archived before the cascade: its open sub-task stays out all the same.
	parent := s.task(seedTask{name: "Old release", project: p, archived: true})
	s.task(seedTask{name: "Left open", project: p, parent: parent, assignee: me, due: new(time.Now())})

	i, _ := getInstance(t)
	mine, total, err := i.MyTasks(t.Context(), projects.MyTasksParams{Workspace: s.ws, User: me, Limit: 10}, tx)
	require.NoError(t, err)
	assert.Empty(t, mine)
	assert.Zero(t, total)
	due, err := i.MyDueTasks(t.Context(), s.ws, me, time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour), tx)
	require.NoError(t, err)
	assert.Equal(t, projects.DueTasks{}, due)
}

func Test_Instance_MoveTaskParent_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261203164844_add_parent_to_projects_activities.sql")
	s := newTasksSeed(t, tx)
	me := s.user()
	p := s.project("Release", 0, false, me)
	parent := s.task(seedTask{name: "Ship release 0.4", project: p, position: 0})
	moved := s.task(seedTask{name: "Write the notes", project: p, position: 1, sprint: 3})
	after := s.task(seedTask{name: "Tag", project: p, position: 2})

	i, m := getInstance(t)
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Maybe()
	subject := func(sub bool) *repository.ProjectActivitySubject {
		if sub {
			return new(repository.ProjectActivitySubjectSubTask)
		}
		return new(repository.ProjectActivitySubjectTask)
	}
	// activities lists the activities of the moved task as a sub-task or
	// as a task, newest first, by detail.
	activities := func(sub bool) []string {
		t.Helper()
		list, _, err := i.ListActivities(t.Context(), projects.ListActivitiesParams{
			Project: p, Subject: subject(sub), SubjectID: new(moved), Limit: 10,
		}, tx)
		require.NoError(t, err)
		out := make([]string, 0, len(list))
		for _, a := range list {
			out = append(out, *a.Details)
		}
		return out
	}
	// moves lists its parent changes.
	moves := func(sub bool) []projects.Activity {
		t.Helper()
		list, _, err := i.ListActivities(t.Context(), projects.ListActivitiesParams{
			Project: p, Subject: subject(sub), SubjectID: new(moved), Limit: 10,
		}, tx)
		require.NoError(t, err)
		out := make([]projects.Activity, 0, len(list))
		for _, a := range list {
			if a.Details != nil && *a.Details == projects.ActivityDetailParent {
				out = append(out, a)
			}
		}
		return out
	}

	t.Run("a task moved under a parent leaves its column and its sprint", func(t *testing.T) {
		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: moved, Parent: types.Patch[types.IDV7]{Set: true, Value: &parent}, Actor: &me,
		}, tx)
		require.NoError(t, err)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&parent), out.ParentTask)
		assert.Nil(t, out.Sprint)
		assert.Equal(t, int32(0), out.Position)

		got, err := i.GetTask(t.Context(), after, tx)
		require.NoError(t, err)
		assert.Equal(t, int32(1), got.Position, "the column closes the gap")
		got, err = i.GetTask(t.Context(), parent, tx)
		require.NoError(t, err)
		assert.Equal(t, int64(1), got.SubTasksCount)

		assert.Equal(t, []string{"sprint", projects.ActivityDetailParent}, activities(true),
			"the sprint it left is logged with the move")
		list := moves(true)
		require.Len(t, list, 1)
		assert.Equal(t, &projects.ActivityParent{
			ID: parent, Number: new(int64(1)), Name: new("Ship release 0.4"),
		}, list[0].Parent)
	})

	t.Run("made a task of its own, it goes back first in its column", func(t *testing.T) {
		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: moved, Parent: types.Patch[types.IDV7]{Set: true}, Actor: &me,
		}, tx)
		require.NoError(t, err)
		assert.False(t, out.ParentTask.Valid)
		assert.Equal(t, int32(0), out.Position)

		list := moves(false)
		require.Len(t, list, 1)
		assert.Equal(t, projects.ActivityDetailParent, *list[0].Details)
		assert.Nil(t, list[0].Parent)
	})

	t.Run("the move keeps the parent's id once it is deleted", func(t *testing.T) {
		require.NoError(t, i.DeleteTask(t.Context(), parent, nil, tx))

		list := moves(true)
		require.Len(t, list, 1)
		assert.Equal(t, &projects.ActivityParent{ID: parent}, list[0].Parent)
	})
}
