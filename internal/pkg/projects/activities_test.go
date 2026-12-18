package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// activityRowColumns matches RETURNING * for InsertProjectActivity.
// activityListColumns extends with the COUNT(1) OVER() window value.
// Brittle on schema drift by design — co-located with the SQL.
var activityRowColumns = []string{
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
}

var activityListColumns = []string{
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
	"parent_number",
	"parent_name",
	"full_count",
}

func Test_Instance_RecordActivity(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		userID := types.NewIDV7Random()
		projectID := types.NewIDV7Random()
		subjectID := types.NewIDV7Random()
		now := time.Now().UTC()
		newID := types.NewIDV7Random()

		m.write.ExpectQuery("-- name: InsertProjectActivity").
			WithArgs(
				userID, projectID,
				repository.ProjectActivitySubjectTask,
				subjectID,
				repository.ProjectActivityActionUpdate,
				pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{},
			).
			WillReturnRows(
				m.write.NewRows(activityRowColumns).
					AddRow(newID, types.NewNullIDV7FromIDV7(&userID), projectID,
						repository.ProjectActivitySubjectTask,
						subjectID,
						repository.ProjectActivityActionUpdate,
						now, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{},
					),
			)

		out, err := i.RecordActivity(t.Context(), projects.RecordActivityParams{
			User:      userID,
			Project:   projectID,
			Subject:   repository.ProjectActivitySubjectTask,
			SubjectID: subjectID,
			Action:    repository.ProjectActivityActionUpdate,
		})
		require.NoError(t, err)
		assert.Equal(t, newID, out.ID)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&userID), out.User)
		assert.Equal(t, repository.ProjectActivitySubjectTask, out.Subject)
		assert.Equal(t, repository.ProjectActivityActionUpdate, out.Action)
		assert.Nil(t, out.Details)
	})

	t.Run("forwards Details when supplied", func(t *testing.T) {
		// Pins the wiring of RecordActivityParams.Details → the
		// pgtype.Text arg of InsertProjectActivity.
		i, m := getInstance(t)
		details := "description"
		now := time.Now().UTC()

		m.write.ExpectQuery("-- name: InsertProjectActivity").
			WithArgs(
				pgxmock.AnyArg(), pgxmock.AnyArg(),
				repository.ProjectActivitySubjectTask,
				pgxmock.AnyArg(),
				repository.ProjectActivityActionUpdate,
				pgtype.Text{
					String: details,
					Valid:  true,
				}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{},
			).
			WillReturnRows(m.write.NewRows(activityRowColumns).
				AddRow(types.NewIDV7Random(), types.NewNullIDV7Random(), types.NewIDV7Random(),
					repository.ProjectActivitySubjectTask,
					types.NewIDV7Random(),
					repository.ProjectActivityActionUpdate,
					now, pgtype.Text{String: details, Valid: true}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
			)
		// A description change marks (here: unmarks) the task.
		m.write.ExpectExec("-- name: SetTaskUpdatedViaApp").
			WithArgs(types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		out, err := i.RecordActivity(t.Context(), projects.RecordActivityParams{
			User:      types.NewIDV7Random(),
			Project:   types.NewIDV7Random(),
			Subject:   repository.ProjectActivitySubjectTask,
			SubjectID: types.NewIDV7Random(),
			Action:    repository.ProjectActivityActionUpdate,
			Details:   &details,
		})
		require.NoError(t, err)
		require.NotNil(t, out.Details)
		assert.Equal(t, "description", *out.Details)
	})

	t.Run("forwards the milestone and the sprint a task left", func(t *testing.T) {
		i, m := getInstance(t)
		milestone, sprint := types.NewIDV7Random(), int32(12)
		milestoneArg := types.NewNullIDV7FromIDV7(&milestone)

		m.write.ExpectQuery("-- name: InsertProjectActivity").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{},
				milestoneArg, db.FromInt4(sprint), types.NullIDV7{}, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows(activityRowColumns).
				AddRow(types.NewIDV7Random(), types.NewNullIDV7Random(), types.NewIDV7Random(),
					repository.ProjectActivitySubjectSubTask, types.NewIDV7Random(),
					repository.ProjectActivityActionUpdate, time.Now().UTC(), pgtype.Text{}, types.NullIDV7{},
					pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, milestoneArg, db.FromString("Beta"),
					db.FromInt4(sprint), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
			)

		out, err := i.RecordActivity(t.Context(), projects.RecordActivityParams{
			User:              types.NewIDV7Random(),
			Project:           types.NewIDV7Random(),
			Subject:           repository.ProjectActivitySubjectSubTask,
			SubjectID:         types.NewIDV7Random(),
			Action:            repository.ProjectActivityActionUpdate,
			PreviousMilestone: &milestone,
			PreviousSprint:    &sprint,
		})
		require.NoError(t, err)
		assert.Equal(t, &projects.ActivityMilestone{ID: milestone, Name: new("Beta")}, out.PreviousMilestone)
		assert.Equal(t, &sprint, out.PreviousSprint)
	})

	t.Run("records the AI app of the context", func(t *testing.T) {
		i, m := getInstance(t)
		app := types.NewIDV7Random()
		taskID := types.NewIDV7Random()
		details := projects.ActivityDetailDescription
		ctx := viaapp.WithMark(t.Context(), viaapp.Mark{App: &app, Name: "Claude"})
		appArg, nameArg := types.NewNullIDV7FromIDV7(&app), db.FromString("Claude")

		m.write.ExpectQuery("-- name: InsertProjectActivity").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), repository.ProjectActivitySubjectTask, taskID,
				repository.ProjectActivityActionUpdate, db.FromString(details), appArg, nameArg, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows(activityRowColumns).
				AddRow(types.NewIDV7Random(), types.NewNullIDV7Random(), types.NewIDV7Random(),
					repository.ProjectActivitySubjectTask, taskID, repository.ProjectActivityActionUpdate,
					time.Now().
						UTC(),
					db.FromString(details),
					appArg, nameArg, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
			)
		m.write.ExpectExec("-- name: SetTaskUpdatedViaApp").
			WithArgs(appArg, nameArg, taskID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		out, err := i.RecordActivity(ctx, projects.RecordActivityParams{
			User:      types.NewIDV7Random(),
			Project:   types.NewIDV7Random(),
			Subject:   repository.ProjectActivitySubjectTask,
			SubjectID: taskID,
			Action:    repository.ProjectActivityActionUpdate,
			Details:   &details,
		})
		require.NoError(t, err)
		assert.Equal(t, &viaapp.Mark{App: &app, Name: "Claude"}, out.ViaApp)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectQuery("-- name: InsertProjectActivity").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
			WillReturnError(assert.AnError)

		_, err := i.RecordActivity(t.Context(), projects.RecordActivityParams{
			User:      types.NewIDV7Random(),
			Project:   types.NewIDV7Random(),
			Subject:   repository.ProjectActivitySubjectTask,
			SubjectID: types.NewIDV7Random(),
			Action:    repository.ProjectActivityActionCreate,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_ListActivities(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("happy path no filters", func(t *testing.T) {
		i, m := getInstance(t)
		uid := types.NewIDV7Random()
		aid1 := types.NewIDV7Random()
		aid2 := types.NewIDV7Random()
		sid := types.NewIDV7Random()

		// All optional filters omitted → pgtype zero values pass through.
		m.read.ExpectQuery("-- name: SelectProjectActivities").
			WithArgs(pid, int32(20), int32(0),
				repository.NullProjectActivitySubject{},
				types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}).
			WillReturnRows(
				m.read.NewRows(activityListColumns).
					AddRow(aid1, types.NewNullIDV7FromIDV7(&uid), pid,
						repository.ProjectActivitySubjectTask, sid,
						repository.ProjectActivityActionCreate, now,
						pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int8{}, pgtype.Text{}, int64(2)).
					AddRow(aid2, types.NewNullIDV7FromIDV7(&uid), pid,
						repository.ProjectActivitySubjectMilestone, sid,
						repository.ProjectActivityActionComplete, now,
						pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int8{}, pgtype.Text{}, int64(2)),
			)

		out, total, err := i.ListActivities(t.Context(), projects.ListActivitiesParams{
			Project: pid,
			Limit:   20,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(2), total)
		require.Len(t, out, 2)
		assert.Equal(t, aid1, out[0].ID)
		assert.Equal(t, repository.ProjectActivityActionCreate, out[0].Action)
	})

	t.Run("forwards subject + subject_id + since + since_date filters", func(t *testing.T) {
		// pgxmock argument-mismatch failure pins the param mapping.
		i, m := getInstance(t)
		since := types.NewIDV7Random()
		sinceDate := now.Add(-time.Hour)
		subjectID := types.NewIDV7Random()
		subj := repository.ProjectActivitySubjectMilestone

		m.read.ExpectQuery("-- name: SelectProjectActivities").
			WithArgs(
				pid, int32(10), int32(5),
				repository.NullProjectActivitySubject{ProjectActivitySubject: subj, Valid: true},
				types.NewNullIDV7FromIDV7(&subjectID),
				types.NewNullIDV7FromIDV7(&since),
				db.FromTime(sinceDate),
			).
			WillReturnRows(m.read.NewRows(activityListColumns))

		out, total, err := i.ListActivities(t.Context(), projects.ListActivitiesParams{
			Project:   pid,
			Subject:   &subj,
			SubjectID: &subjectID,
			Since:     &since,
			SinceDate: &sinceDate,
			Limit:     10,
			Offset:    5,
		})
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Equal(t, int64(0), total)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectProjectActivities").
			WithArgs(pid, int32(20), int32(0),
				repository.NullProjectActivitySubject{},
				types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}).
			WillReturnError(assert.AnError)

		_, _, err := i.ListActivities(t.Context(), projects.ListActivitiesParams{
			Project: pid,
			Limit:   20,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_CountActivities(t *testing.T) {
	pid := types.NewIDV7Random()

	t.Run("no filters", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: CountProjectActivities").
			WithArgs(pid, repository.NullProjectActivitySubject{},
				types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}).
			WillReturnRows(m.read.NewRows([]string{"count"}).AddRow(int64(42)))

		count, err := i.CountActivities(t.Context(), projects.CountActivitiesParams{Project: pid})
		require.NoError(t, err)
		assert.Equal(t, int64(42), count)
	})

	t.Run("forwards every filter", func(t *testing.T) {
		// pgxmock argument-mismatch failure pins the param mapping.
		i, m := getInstance(t)
		since := types.NewIDV7Random()
		subjectID := types.NewIDV7Random()
		subj := repository.ProjectActivitySubjectTask
		sinceDate := time.Now().UTC().Add(-time.Hour)

		m.read.ExpectQuery("-- name: CountProjectActivities").
			WithArgs(
				pid,
				repository.NullProjectActivitySubject{ProjectActivitySubject: subj, Valid: true},
				types.NewNullIDV7FromIDV7(&subjectID),
				types.NewNullIDV7FromIDV7(&since),
				db.FromTime(sinceDate),
			).
			WillReturnRows(m.read.NewRows([]string{"count"}).AddRow(int64(3)))

		count, err := i.CountActivities(t.Context(), projects.CountActivitiesParams{
			Project:   pid,
			Subject:   &subj,
			SubjectID: &subjectID,
			Since:     &since,
			SinceDate: &sinceDate,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(3), count)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: CountProjectActivities").
			WithArgs(pid, repository.NullProjectActivitySubject{},
				types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}).
			WillReturnError(assert.AnError)

		_, err := i.CountActivities(t.Context(), projects.CountActivitiesParams{Project: pid})
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Instance_CleanupActivitiesOnce(t *testing.T) {
	t.Run("happy path deletes rows older than retention", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("projects"), settings.Key("activities.retention_days")).
			Return(uint16(60), nil).Once()
		// The cutoff is computed inside CleanupActivitiesOnce as
		// `time.Now().Add(-60*24h)` — we don't pin the exact value here,
		// only that exactly one DeleteProjectActivitiesBefore exec runs.
		m.write.ExpectExec("-- name: DeleteProjectActivitiesBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 5))

		i.CleanupActivitiesOnce()
	})

	t.Run("settings error logs and skips delete", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("projects"), settings.Key("activities.retention_days")).
			Return(uint16(0), assert.AnError).Once()
		// No m.write.ExpectExec → proves no delete is issued.

		i.CleanupActivitiesOnce()
	})

	t.Run("retention 0 is treated as no-op", func(t *testing.T) {
		// Defensive: validator forbids 0 today, but a stale DB row could
		// still hold 0 if the validator ever loosens.
		i, m := getInstance(t)
		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("projects"), settings.Key("activities.retention_days")).
			Return(uint16(0), nil).Once()

		i.CleanupActivitiesOnce()
	})

	t.Run("delete error logs and returns", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.EXPECT().
			GetUint16(mock.Anything, settings.Key("projects"), settings.Key("activities.retention_days")).
			Return(uint16(60), nil).Once()
		m.write.ExpectExec("-- name: DeleteProjectActivitiesBefore").
			WithArgs(pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		i.CleanupActivitiesOnce()
	})
}
