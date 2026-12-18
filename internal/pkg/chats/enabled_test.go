package chats_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_RequireEnabled(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("on by default", func(t *testing.T) {
		i, _ := getInstance(t)
		require.NoError(t, i.RequireEnabled(t.Context(), ws))
	})

	t.Run("off, the side doors are closed too", func(t *testing.T) {
		i, m := getInstance(t)
		m.chatsOff = true
		require.ErrorIs(t, i.RequireEnabled(t.Context(), ws), chats.ErrDisabled)
		require.ErrorIs(t, i.CheckWatch(t.Context(), user, ws, types.NewIDV7Random()), chats.ErrDisabled)
		require.ErrorIs(t, i.CheckUpload(t.Context(), ws, types.NewIDV7Random(), "image/png",
			chats.Actor{User: user}), chats.ErrDisabled)
		require.ErrorIs(t, i.CheckFileAccess(t.Context(), chats.ChatFile{Workspace: ws},
			chats.Actor{User: user}), chats.ErrDisabled)
		require.ErrorIs(t, i.CheckBackgroundUpload(t.Context(), ws, "image/png", 1), chats.ErrDisabled)
		require.ErrorIs(t, i.CheckBackgroundFileAccess(t.Context(), ws, types.NewIDV7Random(), &user,
			chats.Actor{User: user}), chats.ErrDisabled)
	})
}
