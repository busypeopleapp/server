package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Notifications(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)

	m.EXPECT().EmailMode(mock.Anything, ws, me).Return(repository.ChatEmailModeBatched, nil).Once()
	resp, err := r.HandleGetNotifications(t.Context(), chats.GetNotificationsInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false),
	})
	require.NoError(t, err)
	assert.Equal(t, chats.NotificationsOutput{Email: "batched"}, resp.Response)

	m.EXPECT().SetEmailMode(mock.Anything, ws, me, repository.ChatEmailModeDaily).
		Return(repository.ChatEmailModeDaily, nil).Once()
	resp, err = r.HandlePutNotifications(t.Context(), chats.PutNotificationsInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Email: "daily",
	})
	require.NoError(t, err)
	assert.Equal(t, chats.NotificationsOutput{Email: "daily"}, resp.Response)
}
