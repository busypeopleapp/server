package workspaces_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleDeleteAdminAdmin(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("UnsetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(&wsID), userID, mock.Anything).
			Return(nil).Once()

		_, err := r.HandleDeleteAdminAdmin(t.Context(), workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
		})
		require.NoError(t, err)
	})

	t.Run("error", func(t *testing.T) {
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		userID := types.NewIDV7Random()
		expectPerson(t, m, userID)

		m.ws.On("UnsetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(&wsID), userID, mock.Anything).
			Return(errors.New("db error")).Once()

		_, err := r.HandleDeleteAdminAdmin(t.Context(), workspaces.AdminMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to remove admin")
	})
}
