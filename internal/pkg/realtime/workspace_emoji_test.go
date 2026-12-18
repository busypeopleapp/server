package realtime_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_WorkspaceEmoji(t *testing.T) {
	user, creator, file, ws := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeWorkspaceEmojiChanged, mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).
		Return(nil).
		Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	t.Run("an added emoji comes with its file, creator and date", func(t *testing.T) {
		at := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
		env, err := messages.NewEnvelope(broker.ChannelChat.String(), &messages.WorkspaceEmojiChanged{
			WorkspaceID: ws, Action: "added", Shortcode: "party",
			File:      types.NewNullIDV7FromIDV7(&file),
			CreatedBy: types.NewNullIDV7FromIDV7(&creator),
			CreatedAt: at,
		}, types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, deliver(t.Context(), nil, env))

		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameWorkspaceEmoji, f.Type)
		assert.Equal(t, ws, *f.Workspace)
		assert.JSONEq(t, `{"action":"added","shortcode":"party","file":"`+file.String()+
			`","created_by":"`+creator.String()+`","created_at":"2026-12-14T08:00:00Z"}`, string(f.Data))
	})

	t.Run("a deleted emoji comes with its shortcode only", func(t *testing.T) {
		env, err := messages.NewEnvelope(broker.ChannelChat.String(), &messages.WorkspaceEmojiChanged{
			WorkspaceID: ws, Action: "deleted", Shortcode: "party",
		}, types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, deliver(t.Context(), nil, env))

		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameWorkspaceEmoji, f.Type)
		assert.JSONEq(t, `{"action":"deleted","shortcode":"party"}`, string(f.Data))
	})
}
