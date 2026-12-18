package workspaces_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePutAdmin(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, ws.ID(), userID, mock.Anything).
			Return(true, nil).Once()
		m.ws.On("SetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(new(ws.ID())), userID, mock.Anything).
			Return(nil).Once()

		in := workspaces.MemberInput{UserID: userID,
			Workspace:   ws,
			WorkspaceID: ws.ID()}

		_, err := r.HandlePutAdmin(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("not a member", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, ws.ID(), userID, mock.Anything).
			Return(false, nil).Once()

		in := workspaces.MemberInput{UserID: userID,
			Workspace:   ws,
			WorkspaceID: ws.ID()}

		_, err := r.HandlePutAdmin(t.Context(), in)
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("membership check error", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, ws.ID(), userID, mock.Anything).
			Return(false, errors.New("db error")).Once()

		in := workspaces.MemberInput{UserID: userID,
			Workspace:   ws,
			WorkspaceID: ws.ID()}

		_, err := r.HandlePutAdmin(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to check membership")
	})

	t.Run("set admin error", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, ws.ID(), userID, mock.Anything).
			Return(true, nil).Once()
		m.ws.On("SetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(new(ws.ID())), userID, mock.Anything).
			Return(errors.New("db error")).Once()

		in := workspaces.MemberInput{UserID: userID,
			Workspace:   ws,
			WorkspaceID: ws.ID()}

		_, err := r.HandlePutAdmin(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to set admin")
	})
}
