package projects_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// expectUpdateTaskNoColumn expects a task update changing no column.
func expectUpdateTaskNoColumn(m mocks, tid, pid types.IDV7) {
	now := time.Now().UTC()
	m.write.ExpectQuery("-- name: UpdateTask").
		WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
			false, types.NullIDV7{}, false, types.NullIDV7{}, false, pgtype.Timestamptz{},
			false, types.NullIDV7{}, false, pgtype.Int4{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(taskRowColumns).
			AddRow(tid, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{},
				taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
		)
}

func Test_Instance_TaskLabels(t *testing.T) {
	pid, actor, tid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	category, high := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("updating the labels replaces them and records a labels activity", func(t *testing.T) {
		i, m := getInstance(t)
		set := []labels.Label{{Category: category, Value: high}}
		m.labels.On("SetTaskLabels", mock.Anything, labels.ProjectScope(pid), tid, []types.IDV7{high}, mock.Anything).
			Return(set, nil).Once()

		m.write.ExpectBegin()
		expectUpdateTaskNoColumn(m, tid, pid)
		expectMovedEvents(t, m, taskFixture{id: tid, project: pid}, actor,
			repository.ProjectActivitySubjectTask, "labels")
		m.write.ExpectCommit()

		out, err := i.UpdateTask(
			t.Context(),
			tid,
			projects.UpdateTaskParams{Labels: &[]types.IDV7{high}, Actor: &actor},
		)
		require.NoError(t, err)
		assert.Equal(t, set, out.Labels)
	})

	t.Run("a refused label rolls the update back", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.On("SetTaskLabels", mock.Anything, labels.ProjectScope(pid), tid, mock.Anything, mock.Anything).
			Return(nil, labels.ErrSingleValue).Once()

		m.write.ExpectBegin()
		expectUpdateTaskNoColumn(m, tid, pid)
		m.write.ExpectRollback()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{Labels: &[]types.IDV7{high}, Actor: &actor})
		require.ErrorIs(t, err, labels.ErrSingleValue)
	})

	t.Run("loaded tasks carry their labels", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.ExpectedCalls = nil
		m.labels.On("TasksLabels", mock.Anything, []types.IDV7{tid}).
			Return(map[types.IDV7][]labels.Label{tid: {{Category: category, Value: high}}}, nil).Once()
		now := time.Now().UTC()
		m.read.ExpectQuery("-- name: SelectTaskByID").WithArgs(tid).
			WillReturnRows(m.read.NewRows(taskSelectRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{},
					taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0)),
			)

		out, err := i.GetTask(t.Context(), tid)
		require.NoError(t, err)
		assert.Equal(t, []labels.Label{{Category: category, Value: high}}, out.Labels)
	})
}

func Test_Instance_DeleteLabelValue(t *testing.T) {
	pid := types.NewIDV7Random()
	category, high, low := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	stored := func(t *testing.T, f *labels.Filter) []byte {
		t.Helper()
		raw, err := json.Marshal(f)
		require.NoError(t, err)
		return raw
	}

	t.Run("boards filtering on the value lose it, others are left alone", func(t *testing.T) {
		i, m := getInstance(t)
		both := &labels.Filter{
			Op:       labels.OpTerm,
			Category: category,
			Kind:     labels.KindAny,
			Values:   []types.IDV7{high, low},
		}
		other := &labels.Filter{Op: labels.OpTerm, Category: category, Kind: labels.KindSet}
		touched, untouched := types.NewIDV7Random(), types.NewIDV7Random()
		m.labels.On("DeleteValue", mock.Anything, labels.ProjectScope(pid), high, mock.Anything).Return(nil).Once()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardsLabels").WithArgs(pid).
			WillReturnRows(m.write.NewRows([]string{"id", "labels"}).
				AddRow(touched, stored(t, both)).
				AddRow(untouched, stored(t, other)))
		m.write.ExpectExec("-- name: UpdateProjectBoardLabels").
			WithArgs(stored(t, &labels.Filter{
				Op: labels.OpTerm, Category: category, Kind: labels.KindAny, Values: []types.IDV7{low},
			}), touched).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		require.NoError(t, i.DeleteLabelValue(t.Context(), pid, high, nil))
	})

	t.Run("a refused delete changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.On("DeleteValue", mock.Anything, labels.ProjectScope(pid), high, mock.Anything).
			Return(labels.ErrNoSuchValue).Once()

		m.write.ExpectBegin()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeleteLabelValue(t.Context(), pid, high, nil), labels.ErrNoSuchValue)
	})
}

func Test_Instance_LabelActivities(t *testing.T) {
	pid, actor, category := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("creating a category records a label activity", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.On("CreateCategory", mock.Anything, labels.ProjectScope(pid), labels.CategoryParams{Name: "size"},
			mock.Anything).Return(labels.Category{ID: category, Name: "size"}, nil).Once()

		m.write.ExpectBegin()
		details := pgtype.Text{String: "category", Valid: true}
		m.write.ExpectQuery("-- name: InsertProjectActivity").
			WithArgs(actor, pid, repository.ProjectActivitySubjectLabel, category, repository.ProjectActivityActionCreate,
				details, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows([]string{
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
			}).AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), pid, repository.ProjectActivitySubjectLabel, category,
				repository.ProjectActivityActionCreate, time.Now().UTC(), details, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
			)
		m.write.ExpectCommit()

		c, err := i.CreateLabelCategory(t.Context(), pid, labels.CategoryParams{Name: "size"}, &actor)
		require.NoError(t, err)
		assert.Equal(t, category, c.ID)
	})

	t.Run("without an actor nothing is recorded", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.On("UpdateCategory", mock.Anything, labels.ProjectScope(pid), category, mock.Anything, mock.Anything).
			Return(labels.Category{ID: category}, nil).Once()

		m.write.ExpectBegin()
		m.write.ExpectCommit()

		_, err := i.UpdateLabelCategory(t.Context(), pid, category, labels.CategoryUpdate{}, nil)
		require.NoError(t, err)
	})
}
