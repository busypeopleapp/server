package projects_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// expectAssignees expects the assignees of tasks to be read before a
// change, each already assigned to `assignee`: nobody is notified.
func expectAssignees(m mocks, assignee types.IDV7, tasks ...types.IDV7) {
	rows := m.write.NewRows([]string{"id", "assignee"})
	for _, id := range tasks {
		rows.AddRow(id, types.NewNullIDV7FromIDV7(&assignee))
	}
	m.write.ExpectQuery("-- name: SelectTasksAssigneesForUpdate").WithArgs(tasks).WillReturnRows(rows)
}

// expectAudience expects the check of who an assignment may notify.
func expectAudience(m mocks, project, assignee types.IDV7, among ...types.IDV7) {
	rows := m.write.NewRows([]string{"user"})
	for _, u := range among {
		rows.AddRow(u)
	}
	m.write.ExpectQuery("-- name: SelectTaskAudienceAmong").
		WithArgs(project, []types.IDV7{assignee}).WillReturnRows(rows)
}

// assignedNotification matches the notification of tasks assigned.
func assignedNotification(
	project, assignee types.IDV7,
	actor *types.IDV7,
	tasks ...types.IDV7,
) any {
	return mock.MatchedBy(func(p notifications.NotifyParams) bool {
		var data struct {
			Project types.IDV7   `json:"project"`
			Tasks   []types.IDV7 `json:"tasks"`
		}
		return p.Kind == projects.NotificationTaskAssigned && p.Workspace == taskWorkspace && p.Key == "" &&
			assert.ObjectsAreEqual([]types.IDV7{assignee}, p.Users) && assert.ObjectsAreEqual(actor, p.Actor) &&
			json.Unmarshal(p.Data, &data) == nil && data.Project == project &&
			assert.ObjectsAreEqual(tasks, data.Tasks)
	})
}

func Test_Instance_TaskAssigned(t *testing.T) {
	pid, tid := types.NewIDV7Random(), types.NewIDV7Random()
	actor, ada, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()

	update := func(t *testing.T, m mocks, was types.NullIDV7, assignee, by types.IDV7) {
		t.Helper()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTasksAssigneesForUpdate").WithArgs([]types.IDV7{tid}).
			WillReturnRows(m.write.NewRows([]string{"id", "assignee"}).AddRow(tid, was))
		m.write.ExpectQuery("-- name: UpdateTask").WithArgs(anyArgs(16)...).
			WillReturnRows(m.write.NewRows(taskRowColumns).AddRow(assignedTaskRow(tid, pid, assignee, now)...))
		m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, tid, pid, by, repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "assignee")
	}
	assign := func(assignee, by types.IDV7) projects.UpdateTaskParams {
		return projects.UpdateTaskParams{
			Assignee: types.Patch[types.IDV7]{Set: true, Value: &assignee}, Actor: &by,
		}
	}

	t.Run("a task assigned to someone else notifies the new assignee", func(t *testing.T) {
		i, m := getInstance(t)
		update(t, m, types.NewNullIDV7FromIDV7(&bob), ada, actor)
		expectAudience(m, pid, ada, ada)
		m.notifications.On("Notify", mock.Anything, mock.Anything, assignedNotification(pid, ada, &actor, tid)).
			Return([]types.IDV7{ada}, nil).Once()
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, assign(ada, actor))
		require.NoError(t, err)
	})

	t.Run("the same assignee again is not notified", func(t *testing.T) {
		i, m := getInstance(t)
		update(t, m, types.NewNullIDV7FromIDV7(&ada), ada, actor)
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, assign(ada, actor))
		require.NoError(t, err)
	})

	t.Run("people assigning a task to themselves are not notified", func(t *testing.T) {
		i, m := getInstance(t)
		update(t, m, types.NullIDV7{}, ada, ada)
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, assign(ada, ada))
		require.NoError(t, err)
	})

	t.Run("an assignee who cannot see the project is not notified", func(t *testing.T) {
		i, m := getInstance(t)
		update(t, m, types.NullIDV7{}, ada, actor)
		expectAudience(m, pid, ada)
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, assign(ada, actor))
		require.NoError(t, err)
	})

	t.Run("a failed notification undoes the change", func(t *testing.T) {
		i, m := getInstance(t)
		update(t, m, types.NullIDV7{}, ada, actor)
		expectAudience(m, pid, ada, ada)
		failure := errors.New("no notification")
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.Anything).Return(nil, failure).Once()
		m.write.ExpectRollback()

		_, err := i.UpdateTask(t.Context(), tid, assign(ada, actor))
		require.ErrorIs(t, err, failure)
	})

	t.Run("a task created with an assignee notifies them", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectClaimTaskNumber(m, pid)
		expectLockProject(m, pid)
		expectShift(m, pid, 1, 0, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{})
		m.write.ExpectQuery("-- name: InsertTask").WithArgs(anyArgs(15)...).
			WillReturnRows(m.write.NewRows(taskRowColumns).AddRow(assignedTaskRow(tid, pid, ada, now)...))
		expectBrokerTaskCreated(t, m, tid, pid)
		expectActivityTask(t, m, tid, pid, actor, repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionCreate)
		expectAudience(m, pid, ada, ada)
		m.notifications.On("Notify", mock.Anything, mock.Anything, assignedNotification(pid, ada, &actor, tid)).
			Return([]types.IDV7{ada}, nil).Once()
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid, Name: "T", Assignee: &ada, Actor: &actor,
		})
		require.NoError(t, err)
	})

	t.Run("a bulk change notifies once, of the tasks it assigns only", func(t *testing.T) {
		i, m := getInstance(t)
		free, bobs, already := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		ids := []types.IDV7{free, bobs, already}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTasksAssigneesForUpdate").WithArgs(ids).
			WillReturnRows(m.write.NewRows([]string{"id", "assignee"}).
				AddRow(free, types.NullIDV7{}).
				AddRow(bobs, types.NewNullIDV7FromIDV7(&bob)).
				AddRow(already, types.NewNullIDV7FromIDV7(&ada)))
		rows := m.write.NewRows(taskRowColumns)
		for _, id := range ids {
			rows.AddRow(assignedTaskRow(id, pid, ada, now)...)
		}
		m.write.ExpectQuery("-- name: UpdateTasksBatch").WithArgs(anyArgs(14)...).WillReturnRows(rows)
		m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Times(3)
		for _, id := range ids {
			expectActivityTask(t, m, id, pid, actor, repository.ProjectActivitySubjectTask,
				repository.ProjectActivityActionUpdate, "assignee")
		}
		expectAudience(m, pid, ada, ada)
		m.notifications.On("Notify", mock.Anything, mock.Anything,
			assignedNotification(pid, ada, &actor, free, bobs)).Return([]types.IDV7{ada}, nil).Once()
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project: pid, TaskIDs: ids, Assignee: types.Patch[types.IDV7]{Set: true, Value: &ada}, Actor: &actor,
		})
		require.NoError(t, err)
	})
}

func Test_Instance_TaskAssigned_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	ada, bob, outsider := s.user(), s.user(), s.user()
	pid := s.project("Website", 0, false, ada, bob)
	free := s.task(seedTask{name: "Free", project: pid})
	bobs := s.task(seedTask{name: "Bob's", project: pid, assignee: bob})
	adas := s.task(seedTask{name: "Ada's", project: pid, assignee: ada})
	done := s.task(seedTask{name: "Done", project: pid, completed: true})

	i, m := getInstance(t)
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.store.On("Delete", mock.Anything, mock.Anything).Return(true).Maybe()
	var got []notifications.NotifyParams
	m.notifications.On("Notify", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			got = append(got, args.Get(2).(notifications.NotifyParams))
		}).Return([]types.IDV7{ada}, nil)

	_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
		Project: pid, TaskIDs: []types.IDV7{free, bobs, adas, done},
		Assignee: types.Patch[types.IDV7]{Set: true, Value: &ada}, Actor: &bob,
	}, tx)
	require.NoError(t, err)
	require.Len(t, got, 1, "one notification for the batch")
	assert.Equal(t, []types.IDV7{ada}, got[0].Users)
	assert.Equal(t, s.ws, got[0].Workspace)
	var data struct {
		Tasks []types.IDV7 `json:"tasks"`
	}
	require.NoError(t, json.Unmarshal(got[0].Data, &data))
	assert.ElementsMatch(t, []types.IDV7{free, bobs, done}, data.Tasks)

	// Only one of them is left to do by the time of the email.
	_, err = i.UpdateTask(t.Context(), bobs, projects.UpdateTaskParams{
		Assignee: types.Patch[types.IDV7]{Set: true, Value: &outsider}, Actor: &ada,
	}, tx)
	require.NoError(t, err)
	assert.Len(t, got, 1, "not a member of the project: not notified")
	line, ok := i.DescribeTaskAssigned(t.Context(), tx,
		notifications.Notification{User: ada, Data: got[0].Data}, "Bob", i18n.DefaultLocale)
	require.True(t, ok)
	assert.Equal(t, "Bob assigned you #1 Free", line.Text)
}

func Test_Instance_DescribeTaskAssigned(t *testing.T) {
	pid, user := testhelpers.GetTestDBProject(t), types.NewIDV7Random()
	tasks := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
	data, err := json.Marshal(map[string]any{"project": pid.ID, "tasks": tasks})
	require.NoError(t, err)

	describe := func(t *testing.T, actor string, names ...string) (notifications.EmailLine, bool) {
		t.Helper()
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, errTx := m.write.Begin(t.Context())
		require.NoError(t, errTx)
		rows := m.write.NewRows([]string{"number", "name"})
		for n, name := range names {
			rows.AddRow(int64(n+1), name)
		}
		m.write.ExpectQuery("-- name: SelectTasksStillAssigned").WithArgs(tasks, user).WillReturnRows(rows)
		if len(names) > 1 {
			testhelpers.ExpectCacheGetProject(t, m.store, m.write, pid.ID)
		}
		return i.DescribeTaskAssigned(t.Context(), tx,
			notifications.Notification{User: user, Data: data}, actor, i18n.DefaultLocale)
	}

	t.Run("one task is named", func(t *testing.T) {
		line, ok := describe(t, "Ada", "Ship it")
		require.True(t, ok)
		assert.Equal(t, notifications.EmailLine{
			Kind: mailing.ItemTask, Text: "Ada assigned you #1 Ship it", Subject: "Ship it", Place: "Projects",
		}, line)
	})

	t.Run("without an actor", func(t *testing.T) {
		line, ok := describe(t, "", "Ship it")
		require.True(t, ok)
		assert.Equal(t, "#1 Ship it was assigned to you", line.Text)
	})

	t.Run("several tasks are counted, in their project", func(t *testing.T) {
		line, ok := describe(t, "Ada", "Ship it", "Test it")
		require.True(t, ok)
		assert.Equal(t, "Ada assigned you 2 tasks in "+pid.Name, line.Text)
		assert.Equal(t, pid.Name, line.Subject)
	})

	t.Run("left out once no task is left to do", func(t *testing.T) {
		_, ok := describe(t, "Ada")
		assert.False(t, ok)
	})

	t.Run("left out with unreadable data", func(t *testing.T) {
		i, _ := getInstance(t)
		_, ok := i.DescribeTaskAssigned(t.Context(), nil,
			notifications.Notification{User: user, Data: json.RawMessage(`[]`)}, "Ada", i18n.DefaultLocale)
		assert.False(t, ok)
	})
}

// assignedTaskRow is the row of a task assigned to someone.
func assignedTaskRow(id, project, assignee types.IDV7, now time.Time) []any {
	return []any{
		id, project, types.NullIDV7{}, "T", types.NewNullIDV7FromIDV7(&assignee), types.NullIDV7{},
		pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}, types.NullIDV7{}, now, now,
		types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{},
		types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false,
	}
}

// anyArgs matches the `n` arguments of a query tested elsewhere.
func anyArgs(n int) []any {
	out := make([]any, n)
	for idx := range out {
		out[idx] = pgxmock.AnyArg()
	}
	return out
}
