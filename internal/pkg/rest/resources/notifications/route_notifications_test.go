package notifications_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/rest/resources/notifications"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Notifications(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("lists the caller's unread notifications", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		in := notifications.ListInput{Unread: true, WorkspaceID: ws}
		in.Session.User = user
		m.On("List", mock.Anything, module.ListParams{
			Workspace: ws, User: user, UnreadOnly: true, Limit: in.Limit(), Offset: in.Offset(),
		}).Return([]module.Notification{{ID: id, Kind: "document.mention", Data: []byte(`{"document":"d"}`),
			CreatedAt: time.Now()}}, int64(1), nil).Once()

		resp, err := r.HandleList(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(notifications.ListOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "document.mention", out.List[0].Kind)
		assert.JSONEq(t, `{"document":"d"}`, string(out.List[0].Data))
	})

	t.Run("counts the unread ones", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("UnreadCount", mock.Anything, ws, user).Return(int64(3), nil).Once()
		in := notifications.UnreadCountInput{WorkspaceID: ws}
		in.Session.User = user

		resp, err := r.HandleUnreadCount(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, notifications.UnreadCountOutput{Unread: 3}, resp.Response)
	})

	t.Run("marks some read", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.On("MarkRead", mock.Anything, ws, user, []types.IDV7{id}).Return(int64(1), nil).Once()
		in := notifications.ReadInput{IDs: []types.IDV7{id}, WorkspaceID: ws}
		in.Session.User = user

		resp, err := r.HandleRead(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, notifications.ReadOutput{Read: 1}, resp.Response)
	})
}
