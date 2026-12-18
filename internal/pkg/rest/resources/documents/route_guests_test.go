package documents_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_Guests(t *testing.T) {
	ws, me, page, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	viewer := docsModule.Viewer{User: me, Admin: true}
	caller := func(t *testing.T) workspace.AuthenticatedWorkspaceUser {
		t.Helper()
		w := wsMocks.NewWorkspace(t)
		w.On("IsAdmin", mock.Anything, me).Return(true, nil)
		var in workspace.AuthenticatedWorkspaceUser
		in.WorkspaceID, in.Workspace, in.Session.User = ws, w, me
		return in
	}
	invitation := guests.Invitation{ID: id, Email: "ann@example.com", CanApprove: true}

	t.Run("invited, to approve unless told", func(t *testing.T) {
		for _, approve := range []*bool{nil, new(false)} {
			r, m := getInstance(t)
			m.guests.EXPECT().
				InviteToPage(mock.Anything, ws, page, viewer, []string{"ann@example.com"}, approve == nil).
				Return([]guests.Invitation{invitation}, nil).
				Once()
			resp, err := r.HandlePostGuests(t.Context(), documents.PostGuestsInput{
				AuthenticatedWorkspaceUser: caller(t), DocumentID: page, Emails: []string{"ann@example.com"},
				CanApprove: approve,
			})
			require.NoError(t, err)
			assert.Equal(t, http.StatusCreated, resp.StatusCode)
		}
	})

	t.Run("listed", func(t *testing.T) {
		r, m := getInstance(t)
		m.guests.EXPECT().PageInvitations(mock.Anything, ws, page, viewer).
			Return([]guests.Invitation{invitation}, nil).Once()
		resp, err := r.HandleGetGuests(t.Context(), documents.DocumentInput{
			AuthenticatedWorkspaceUser: caller(t), DocumentID: page,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(documents.GuestsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "expired", out.List[0].State)
	})

	t.Run("revoked", func(t *testing.T) {
		for err, want := range map[error]resterrors.ErrorType{
			nil:                          "",
			guests.ErrNoSuchInvitation:   resterrors.NotFound,
			docsModule.ErrForbidden:      resterrors.Forbidden,
			docsModule.ErrNoSuchDocument: resterrors.NotFound,
			guests.ErrUnavailable:        resterrors.GuestAccessDisabled,
		} {
			r, m := getInstance(t)
			m.guests.EXPECT().RevokePageInvitation(mock.Anything, ws, page, viewer, id).Return(err).Once()
			_, got := r.HandleDeleteGuest(t.Context(), documents.GuestInput{
				AuthenticatedWorkspaceUser: caller(t), DocumentID: page, ID: id,
			})
			if err == nil {
				require.NoError(t, got)
				continue
			}
			restErr, ok := errors.AsType[*resterrors.Error](got)
			require.True(t, ok, err.Error())
			assert.Equal(t, want, restErr.Type, err.Error())
		}
	})
}
