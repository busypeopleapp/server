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

func Test_Resource_HandleDeleteAdmin(t *testing.T) {
	t.Run("an admin cannot revoke their own rights", func(t *testing.T) {
		r, _ := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()

		in := workspaces.MemberInput{UserID: userID}
		in.Workspace, in.WorkspaceID = ws, ws.ID()
		in.Session.User = userID

		_, err := r.HandleDeleteAdmin(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		require.Equal(t, resterrors.SelfAdmin, restErr.Type)
	})

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("UnsetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(new(ws.ID())), userID, mock.Anything).
			Return(nil).Once()

		in := workspaces.MemberInput{UserID: userID,
			Workspace:   ws,
			WorkspaceID: ws.ID()}

		_, err := r.HandleDeleteAdmin(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("error", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("UnsetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(new(ws.ID())), userID, mock.Anything).
			Return(errors.New("db error")).Once()

		in := workspaces.MemberInput{UserID: userID,
			Workspace:   ws,
			WorkspaceID: ws.ID()}

		_, err := r.HandleDeleteAdmin(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to remove admin")
	})
}
