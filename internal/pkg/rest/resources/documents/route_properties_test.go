package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Properties(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an editor sets them", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)
		category, value := types.NewIDV7Random(), types.NewIDV7Random()
		m.documents.On("LabelCategories", mock.Anything, wsID).Return([]labels.Category{{
			ID: category, Name: "team", Color: labels.DefaultColor,
			Values: []labels.Value{{ID: value, Category: category, Name: "Ops", Color: labels.DefaultColor}},
		}}, nil)
		date := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
		m.documents.On("SetProperties", mock.Anything, wsID, id, mock.MatchedBy(func(p docsModule.SetPropertiesParams) bool {
			return p.Status != nil && *p.Status == docsModule.Status("in_review") && p.ReviewDate.Equal(date) &&
				assert.Equal(t, []types.IDV7{value}, p.Labels) && *p.Actor == user
		})).
			Return(docsModule.Properties{
				Status: new(docsModule.Status("in_review")), ReviewDate: &date,
				Labels: []labels.Label{{Category: category, Value: value}},
			}, nil).
			Once()

		in := documents.PutPropertiesInput{
			DocumentID: id, WorkspaceID: wsID, Workspace: ws,
			Status: new("in_review"), ReviewDate: new("2026-12-24"), Labels: []string{"TEAM::ops"},
		}
		in.Session.User = user
		resp, err := r.HandlePutProperties(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.PropertiesOutput)
		require.True(t, ok)
		assert.Equal(t, "in_review", *out.Status)
		assert.Equal(t, "2026-12-24", *out.ReviewDate)
		assert.Equal(t, []types.IDV7{}, out.Reviewers)
		require.Len(t, out.Labels, 1)
		assert.Equal(t, "team", out.Labels[0].Category.Name)
		assert.Equal(t, "Ops", out.Labels[0].Value.Name)
	})

	t.Run("a viewer cannot set them", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)

		in := documents.PutPropertiesInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		_, err := r.HandlePutProperties(t.Context(), in)
		require.Error(t, err)
	})

	t.Run("an unknown reviewer is refused", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)
		m.documents.On("SetProperties", mock.Anything, wsID, id, mock.Anything).
			Return(docsModule.Properties{}, docsModule.ErrInvalidReviewer).Once()

		in := documents.PutPropertiesInput{
			DocumentID: id, WorkspaceID: wsID, Workspace: ws, Reviewers: []types.IDV7{types.NewIDV7Random()},
		}
		in.Session.User = user
		_, err := r.HandlePutProperties(t.Context(), in)
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}

func Test_Resource_PageLabels(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("a member cannot manage page labels", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()

		in := documents.PostLabelCategoryInput{WorkspaceID: wsID, Workspace: ws, Name: "team"}
		in.Session.User = user
		_, err := r.HandlePostLabelCategory(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an admin creates a category", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Maybe()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("CreateLabelCategory", mock.Anything, wsID, labels.CategoryParams{Name: "team", Multiple: true}).
			Return(labels.Category{ID: types.NewIDV7Random(), Name: "team", Multiple: true}, nil).Once()

		in := documents.PostLabelCategoryInput{WorkspaceID: wsID, Workspace: ws, Name: "team", Multiple: true}
		in.Session.User = user
		resp, err := r.HandlePostLabelCategory(t.Context(), in)
		require.NoError(t, err)
		assert.True(t, resp.Response.(labelsrest.LabelCategoryOutput).Multiple)
	})

	t.Run("a used name conflicts", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Maybe()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("CreateLabelCategory", mock.Anything, wsID, mock.Anything).
			Return(labels.Category{}, labels.ErrUsedName).Once()

		in := documents.PostLabelCategoryInput{WorkspaceID: wsID, Workspace: ws, Name: "team"}
		in.Session.User = user
		_, err := r.HandlePostLabelCategory(t.Context(), in)
		requireRestError(t, err, resterrors.Conflict)
	})
}
