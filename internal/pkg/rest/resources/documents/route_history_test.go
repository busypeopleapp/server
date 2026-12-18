package documents_test

import (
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

func Test_Resource_Approvals(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a page with reviewers is approved by them only", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)
		m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceApprovals).Return(nil).Once()
		m.documents.On("Properties", mock.Anything, id).
			Return(docsModule.Properties{Reviewers: []types.IDV7{types.NewIDV7Random()}}, nil).Once()

		in := documents.PutApprovalInput{
			WorkspaceID: wsID, Workspace: ws, DocumentID: id, Version: 2, Decision: "approved",
		}
		in.Session.User = user
		_, err := r.HandlePutApproval(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("approving an older version conflicts", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceApprovals).Return(nil).Once()
		m.documents.On("Properties", mock.Anything, id).Return(docsModule.Properties{}, nil).Once()
		m.documents.On("Approve", mock.Anything, mock.Anything).
			Return(docsModule.Approval{}, docsModule.ErrNotLatestVersion).Once()

		in := documents.PutApprovalInput{
			WorkspaceID: wsID, Workspace: ws, DocumentID: id, Version: 1, Decision: "approved",
		}
		in.Session.User = user
		_, err := r.HandlePutApproval(t.Context(), in)
		requireRestError(t, err, resterrors.Conflict)
	})

	t.Run("a guest's approval names them, and no member", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		who := docsModule.ApprovalGuest{ID: types.NewIDV7Random(), Name: "Cleo", Email: "cleo@example.com"}
		m.documents.On("Approvals", mock.Anything, id, int32(2)).Return([]docsModule.Approval{
			{Version: 2, User: user, Decision: "approved"}, {Version: 2, Guest: &who, Decision: "approved"},
		}, nil).Once()

		in := documents.ApprovalsInput{WorkspaceID: wsID, Workspace: ws, DocumentID: id, Version: 2}
		in.Session.User = user
		resp, err := r.HandleGetApprovals(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, documents.ApprovalsOutput{Version: 2, List: []documents.ApprovalOutput{
			{Version: 2, User: &user, Decision: "approved"},
			{
				Version:  2,
				Guest:    &documents.ApprovalGuestOutput{ID: who.ID, Name: "Cleo", Email: who.Email},
				Decision: "approved",
			},
		}}, resp.Response)
	})
}
