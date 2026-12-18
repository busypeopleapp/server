package documents_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Instance_SetProperties(t *testing.T) {
	ws, id, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	reviewer, category, value := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	date := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	t.Run("replaces status, review date, reviewers and labels", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: id, Workspace: ws}.values()...))
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{reviewer}).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(reviewer))
		m.write.ExpectExec("-- name: DeleteDocumentReviewers").WithArgs(id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertDocumentReviewers").WithArgs(id, []types.IDV7{reviewer}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		set := []labels.Label{{Category: category, Value: value}}
		m.labels.On("SetDocumentLabels", mock.Anything, labels.PagesScope(ws), id, []types.IDV7{value}, mock.Anything).
			Return(set, nil).Once()
		status := repository.NullDocumentStatus{DocumentStatus: repository.DocumentStatusInReview, Valid: true}
		m.write.ExpectQuery("-- name: UpsertDocumentProperties").
			WithArgs(id, status, db.FromDate(date), types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(pgxmock.NewRows([]string{"status", "review_date", "updated_at", "updated_by"}).
				AddRow(status, db.FromDate(date), time.Now(), types.NewNullIDV7FromIDV7(&actor)))
		expectLive(m, documents.EventPropertiesChanged)
		m.write.ExpectCommit()

		p, err := i.SetProperties(t.Context(), ws, id, documents.SetPropertiesParams{
			Status:     new(repository.DocumentStatusInReview),
			ReviewDate: &date,
			Reviewers:  []types.IDV7{reviewer, reviewer},
			Labels:     []types.IDV7{value},
			Actor:      &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{reviewer}, p.Reviewers, "a reviewer given twice counts once")
		assert.Equal(t, set, p.Labels)
		assert.Equal(t, date, *p.ReviewDate)
	})

	t.Run("a refused label rolls everything back", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: id, Workspace: ws}.values()...))
		m.write.ExpectExec("-- name: DeleteDocumentReviewers").WithArgs(id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.labels.On("SetDocumentLabels", mock.Anything, labels.PagesScope(ws), id, []types.IDV7{value}, mock.Anything).
			Return(nil, labels.ErrNoSuchValue).Once()
		m.write.ExpectRollback()

		_, err := i.SetProperties(t.Context(), ws, id, documents.SetPropertiesParams{Labels: []types.IDV7{value}})
		require.ErrorIs(t, err, labels.ErrNoSuchValue)
	})

	t.Run("an unknown status is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.SetProperties(t.Context(), ws, id, documents.SetPropertiesParams{
			Status: new(documents.Status("done")),
		})
		require.ErrorIs(t, err, documents.ErrInvalidStatus)
	})
}

func Test_Instance_PageLabels(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("a category change publishes labels.changed in its transaction", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.labels.On("CreateCategory", mock.Anything, labels.PagesScope(ws), labels.CategoryParams{Name: "team"},
			mock.Anything).Return(labels.Category{Name: "team"}, nil).Once()
		expectLive(m, documents.EventLabelsChanged)
		m.write.ExpectCommit()

		c, err := i.CreateLabelCategory(t.Context(), ws, labels.CategoryParams{Name: "team"})
		require.NoError(t, err)
		assert.Equal(t, "team", c.Name)
	})

	t.Run("a refused change publishes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.labels.On("DeleteValue", mock.Anything, labels.PagesScope(ws), id, mock.Anything).
			Return(labels.ErrNoSuchValue).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeleteLabelValue(t.Context(), ws, id), labels.ErrNoSuchValue)
	})
}

func Test_Instance_LabelCounts(t *testing.T) {
	ws, value := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.read.ExpectQuery("-- name: CountDocumentsLabels").
		WithArgs(ws, true, []types.IDV7(nil), types.IDV7{}, []types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil),
			[]types.IDV7(nil)).
		WillReturnRows(pgxmock.NewRows([]string{"kind", "id", "items"}).AddRow("value", value, int64(2)))

	got, err := i.LabelCounts(t.Context(), ws, &documents.Viewer{Admin: true})
	require.NoError(t, err)
	assert.Equal(t, int64(2), got.Values[value])
}

func Test_Instance_NotifyDueReviews(t *testing.T) {
	ws, id, owner := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	date := db.FromDate(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))

	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("documents.reviews").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectDueReviews").WithArgs(int32(500), db.FromDate(now)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace", "name", "review_date"}).
			AddRow(id, ws, "Spec", date))
	// No reviewers: the owners are told.
	m.write.ExpectQuery("-- name: SelectDocumentReviewers").WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{"user"}))
	m.write.ExpectQuery("-- name: SelectDocumentOwners").WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(owner))
	m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
		WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: id, Workspace: ws}.values()...))
	m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{owner}).
		WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(owner))
	w := wsMocks.NewWorkspace(t)
	m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
	w.On("IsAdmin", mock.Anything, owner, mock.Anything).Return(true, nil).Once()
	m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
		return assert.Equal(t, []types.IDV7{owner}, p.Users) &&
			assert.Equal(t, documents.NotificationReviewDue+":"+id.String()+":2026-12-23", p.Key)
	})).Return(nil, nil).Once()
	m.write.ExpectExec("-- name: MarkReviewNotified").WithArgs(id).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	m.write.ExpectCommit()

	n, err := i.NotifyDueReviews(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}
