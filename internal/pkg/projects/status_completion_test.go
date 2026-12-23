package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// expectCompletedByStatus stages the completion of task `f`, now in
// `status`: what SetTaskCompleted(true) publishes and records.
func expectCompletedByStatus(t testing.TB, m mocks, f taskFixture, status types.NullIDV7, actor types.IDV7) {
	t.Helper()
	now := time.Now().UTC()
	m.write.ExpectQuery("-- name: SetTaskCompleted").
		WithArgs(f.id, true, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(taskRowColumns).
			AddRow(f.id, f.project, f.parent, "T", types.NullIDV7{}, status,
				pgtype.Timestamptz{}, db.FromTime(now), pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1),
				pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false))
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskCompleted) bool {
			return msg.TaskID == f.id && msg.Completed && !msg.Closed
		}), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	expectActivityTask(t, m, f.id, f.project, actor,
		repository.ProjectActivitySubjectTask, repository.ProjectActivityActionComplete)
}

func Test_Instance_MoveTask_CompletingStatus(t *testing.T) {
	pid, actor := types.NewIDV7Random(), types.NewIDV7Random()
	fromID, toID := types.NewIDV7Random(), types.NewIDV7Random()
	from, to := types.NewNullIDV7FromIDV7(&fromID), types.NewNullIDV7FromIDV7(&toID)

	for name, tc := range map[string]struct {
		completed, closed      bool
		reopen                 bool
		toCompletes            bool
		fromCompletes          *bool // nil: the status left is not read.
		wantComplete, wantOpen bool
	}{
		"an open task is completed":                            {toCompletes: true, wantComplete: true},
		"a completed task stays so":                            {completed: true, toCompletes: true},
		"a completed task leaving one is reopened":             {completed: true, fromCompletes: new(true), wantOpen: true},
		"a completed task leaving another status is kept":      {completed: true, fromCompletes: new(false)},
		"a closed task stays closed":                           {closed: true, toCompletes: true},
		"a closed task leaving one stays closed":               {closed: true},
		"the status wins over reopen":                          {completed: true, reopen: true, toCompletes: true},
		"a closed task moved with reopen is completed instead": {closed: true, reopen: true, toCompletes: true, wantComplete: true},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			task := taskFixture{
				id: types.NewIDV7Random(), project: pid, status: from, completed: tc.completed, closed: tc.closed,
			}
			self := types.NewNullIDV7FromIDV7(&task.id)

			m.write.ExpectBegin()
			expectLockTask(m, task)
			m.write.ExpectQuery("-- name: SelectTaskStatusOfProject").WithArgs(pid, toID).
				WillReturnRows(statusRow(m, toID, pid, true, nil, tc.toCompletes))
			if tc.fromCompletes != nil {
				m.write.ExpectQuery("-- name: SelectTaskStatusByID").WithArgs(fromID).
					WillReturnRows(statusRow(m, fromID, pid, true, nil, *tc.fromCompletes))
			}
			expectShift(m, pid, -1, 1, self, types.NullIDV7{}, from)
			expectShift(m, pid, 1, 0, self, types.NullIDV7{}, to)
			expectPlacement(m, task, to, 0)
			expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectTask, "status")
			if tc.wantComplete {
				expectCompletedByStatus(t, m, task, to, actor)
			}
			if tc.wantOpen {
				expectReopen(t, m, task, to, actor)
			}
			m.write.ExpectCommit()
			if tc.wantComplete || tc.wantOpen {
				expectInvalidateProjectCache(t, m, pid)
			}

			count := testhelpers.WatchMetric(t, "bp_projects_tasks_completed_total")
			out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
				Task:   task.id,
				Status: types.Patch[types.IDV7]{Set: true, Value: &toID},
				Reopen: tc.reopen,
				Actor:  &actor,
			})
			require.NoError(t, err)
			assert.True(t, out.Activity.Valid, "the status activity, to open a thread on")
			if tc.wantComplete {
				assert.NotNil(t, out.CompletedAt)
				count(1)
			} else {
				count(0)
			}
		})
	}
}

func Test_Instance_UpdateTaskStatus_Completes(t *testing.T) {
	pid, sid := types.NewIDV7Random(), types.NewIDV7Random()
	for name, tc := range map[string]struct {
		before, after bool
		want          *int64
	}{
		"turned on, it tells how many tasks stay open": {after: true, want: new(int64(2))},
		"already on, nothing is counted":               {before: true, after: true},
		"turned off, nothing is counted":               {before: true},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectTaskStatusByID").WithArgs(sid).
				WillReturnRows(statusRow(m, sid, pid, true, []types.IDV7{}, tc.before))
			m.write.ExpectQuery("-- name: UpdateTaskStatus").
				WithArgs(sid, pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, []types.IDV7(nil),
					pgtype.Float8{}, pgtype.Float8{}, db.FromBool(tc.after)).
				WillReturnRows(statusRow(m, sid, pid, true, []types.IDV7{}, tc.after))
			if tc.want != nil {
				m.write.ExpectQuery("-- name: CountOpenTasksWithStatus").WithArgs(sid).
					WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(*tc.want))
			}
			m.write.ExpectCommit()

			s, err := i.UpdateTaskStatus(t.Context(), sid, projects.UpdateTaskStatusParams{Completes: &tc.after})
			require.NoError(t, err)
			assert.Equal(t, tc.after, s.Completes)
			assert.Equal(t, tc.want, s.OpenTasks)
		})
	}
}
