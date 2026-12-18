package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_StartHere(t *testing.T) {
	user, doc := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the pages, with their access and labels", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Once()
		category, value := types.NewIDV7Random(), types.NewIDV7Random()
		m.documents.On("StartHere", mock.Anything, ws.ID(), docsModule.Viewer{User: user}).
			Return([]docsModule.StartHerePage{{
				ID: doc, Name: "Welcome", Profile: docsModule.ProfilePage,
				Labels: []labels.Label{{Category: category, Value: value}},
			}}, nil).Once()
		expectDocumentLevel(m, ws.ID(), doc, docsModule.LevelView)
		m.documents.On("LabelCategories", mock.Anything, ws.ID()).Return([]labels.Category{{
			ID: category, Name: "Audience", Values: []labels.Value{{ID: value, Name: "Everyone"}},
		}}, nil).Once()

		in := documents.StartHereInput{}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandleGetStartHere(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.StartHereOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "Welcome", out.List[0].Name)
		assert.Equal(t, "view", out.List[0].Access)
		require.Len(t, out.List[0].Labels, 1)
	})

	t.Run("only workspace admins pin, unpin and order", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Times(3)
		in := documents.DocumentInput{DocumentID: doc}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		_, err := r.HandlePutStartHere(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
		_, err = r.HandleDeleteStartHere(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
		order := documents.StartHereOrderInput{IDs: []types.IDV7{doc}}
		order.WorkspaceID, order.Workspace, order.Session.User = ws.ID(), ws, user
		_, err = r.HandlePutStartHereOrder(t.Context(), order)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an admin pins; a description or the 51st page is a 422", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Maybe()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Times(3)
		in := documents.DocumentInput{DocumentID: doc}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		m.documents.On("PinStartHere", mock.Anything, ws.ID(), doc, user).Return(nil).Once()
		_, err := r.HandlePutStartHere(t.Context(), in)
		require.NoError(t, err)
		for _, refused := range []error{docsModule.ErrNotPage, docsModule.ErrTooManyStartHere} {
			m.documents.On("PinStartHere", mock.Anything, ws.ID(), doc, user).Return(refused).Once()
			_, err = r.HandlePutStartHere(t.Context(), in)
			requireRestError(t, err, resterrors.InvalidRequest)
		}
	})
}
