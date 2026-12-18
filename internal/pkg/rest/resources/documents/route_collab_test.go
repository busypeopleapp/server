package documents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_PostSteps(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()
	steps := []json.RawMessage{json.RawMessage(`{"stepType":"addMark"}`)}

	for level, commentOnly := range map[docsModule.Level]bool{
		docsModule.LevelComment: true, docsModule.LevelEdit: false,
	} {
		t.Run("steps are limited to comment marks below the edit level", func(t *testing.T) {
			ws := testhelpers.GetTestWorkspace(t)
			wsID := ws.ID()
			asMember(ws, user)
			r, m := getInstance(t)
			expectPage(m, wsID, id)
			expectDocumentLevel(m, wsID, id, level)
			m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceCoediting).Return(nil).Once()
			m.documents.On("PushSteps", mock.Anything, mock.MatchedBy(func(p docsModule.PushStepsParams) bool {
				return p.Document == id && p.CommentOnly == commentOnly
			})).Return(int32(5), nil).Once()

			in := documents.PostStepsInput{
				DocumentID:      id,
				DocumentVersion: 1,
				Version:         4,
				ClientID:        "tab",
				Steps:           steps,
			}
			in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
			resp, err := r.HandlePostSteps(t.Context(), in)
			require.NoError(t, err)
			assert.Equal(t, documents.PushedStepsOutput{Version: 5}, resp.Response)
		})
	}

	t.Run("a commenter's other step is a 403", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceCoediting).Return(nil).Once()
		m.documents.On("PushSteps", mock.Anything, mock.Anything).Return(int32(0), docsModule.ErrCommentSteps).Once()

		in := documents.PostStepsInput{DocumentID: id, DocumentVersion: 1, Version: 4, ClientID: "tab", Steps: steps}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePostSteps(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("a reader cannot send steps", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)

		in := documents.PostStepsInput{DocumentID: id, DocumentVersion: 1, Version: 4, ClientID: "tab", Steps: steps}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePostSteps(t.Context(), in)
		require.Error(t, err)
	})
}
