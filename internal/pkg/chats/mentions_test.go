package chats_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_UnreadMentions(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("one count, private chats when the workspace has them", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: CountUnreadMentions").WithArgs(ws, me, true).
			WillReturnRows(pgxmock.NewRows([]string{"mentions"}).AddRow(int64(4)))
		n, err := i.UnreadMentions(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Equal(t, int64(4), n)
	})

	t.Run("none when the workspace has no chats", func(t *testing.T) {
		i, m := getInstance(t)
		m.chatsOff = true
		n, err := i.UnreadMentions(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Zero(t, n)
	})
}
