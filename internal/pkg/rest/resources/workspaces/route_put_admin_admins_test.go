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
)

func Test_Resource_HandlePutAdminAdmin(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, wsID, userID, mock.Anything).
			Return(true, nil).Once()
		m.ws.On("SetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(&wsID), userID, mock.Anything).
			Return(nil).Once()

		_, err := r.HandlePutAdminAdmin(t.Context(), workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
		})
		require.NoError(t, err)
	})

	t.Run("not a member", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, wsID, userID, mock.Anything).
			Return(false, nil).Once()

		_, err := r.HandlePutAdminAdmin(t.Context(), workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("membership check error", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, wsID, userID, mock.Anything).
			Return(false, errors.New("db error")).Once()

		_, err := r.HandlePutAdminAdmin(t.Context(), workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to check membership")
	})

	t.Run("set admin error", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("IsMember", mock.Anything, wsID, userID, mock.Anything).
			Return(true, nil).Once()
		m.ws.On("SetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(&wsID), userID, mock.Anything).
			Return(errors.New("db error")).Once()

		_, err := r.HandlePutAdminAdmin(t.Context(), workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to set admin")
	})
}
