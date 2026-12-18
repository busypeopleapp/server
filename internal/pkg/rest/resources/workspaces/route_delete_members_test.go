package workspaces_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleDeleteMember(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsAdmin", mock.Anything, ws.ID(), userID).Return(false, nil).Once()
		m.ws.On("RemoveMember", mock.Anything, ws.ID(), userID, mock.Anything).
			Return(nil).Once()

		in := workspaces.MemberInput{UserID: userID}
		in.Workspace, in.WorkspaceID = ws, ws.ID()

		_, err := r.HandleDeleteMember(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("an admin cannot be removed", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsAdmin", mock.Anything, ws.ID(), userID).Return(true, nil).Once()

		in := workspaces.MemberInput{UserID: userID}
		in.Workspace, in.WorkspaceID = ws, ws.ID()

		_, err := r.HandleDeleteMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		require.Equal(t, resterrors.MemberIsAdmin, restErr.Type)
	})

	t.Run("error", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsAdmin", mock.Anything, ws.ID(), userID).Return(false, nil).Once()
		m.ws.On("RemoveMember", mock.Anything, ws.ID(), userID, mock.Anything).
			Return(errors.New("db error")).Once()

		in := workspaces.MemberInput{UserID: userID}
		in.Workspace, in.WorkspaceID = ws, ws.ID()

		_, err := r.HandleDeleteMember(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to remove member")
	})
}
