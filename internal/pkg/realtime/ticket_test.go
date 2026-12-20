package realtime_test

import (
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Tickets(t *testing.T) {
	user, session := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a browser's ticket stores the user and session for 30 seconds", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("Set", mock.Anything,
			mock.MatchedBy(func(k string) bool { return strings.HasPrefix(k, prefix+":ticket:") }),
			user.String()+":"+session.String(), realtime.TicketTTL,
		).Return(redis.NewStatusResult("OK", nil)).Once()

		token, expires, err := i.CreateTicket(t.Context(), user, session, false)
		require.NoError(t, err)
		assert.Len(t, token, 43)
		assert.False(t, expires.IsZero())
	})

	t.Run("a native client's ticket is marked, and read back so", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("Set", mock.Anything,
			mock.MatchedBy(func(k string) bool { return strings.HasPrefix(k, prefix+":ticket:") }),
			user.String()+":"+session.String()+":native", realtime.TicketTTL,
		).Return(redis.NewStatusResult("OK", nil)).Once()
		token, _, err := i.CreateTicket(t.Context(), user, session, true)
		require.NoError(t, err)

		m.redis.On("GetDel", mock.Anything, prefix+":ticket:"+token).
			Return(redis.NewStringResult(user.String()+":"+session.String()+":native", nil)).Once()
		got, err := i.ConsumeTicket(t.Context(), token)
		require.NoError(t, err)
		assert.Equal(t, user, got.User)
		assert.Equal(t, session, got.Session)
		assert.True(t, got.Native)
	})

	t.Run("consuming a ticket of the format before the flag reads a browser's, once", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("GetDel", mock.Anything, prefix+":ticket:abc").
			Return(redis.NewStringResult(user.String()+":"+session.String(), nil)).Once()
		got, err := i.ConsumeTicket(t.Context(), "abc")
		require.NoError(t, err)
		assert.Equal(t, user, got.User)
		assert.Equal(t, session, got.Session)
		assert.False(t, got.Native)
		assert.Nil(t, got.Integration)
	})

	t.Run("an integration's ticket remembers its integration", func(t *testing.T) {
		i, m := getInstance(t)
		it := realtime.IntegrationTicket{
			Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), Bot: types.NewIDV7Random(),
			Generation: 3,
		}
		var stored string
		m.redis.On("Set", mock.Anything,
			mock.MatchedBy(func(k string) bool { return strings.HasPrefix(k, prefix+":ticket:") }),
			mock.MatchedBy(func(v string) bool { stored = v; return true }), realtime.TicketTTL,
		).Return(redis.NewStatusResult("OK", nil)).Once()
		token, _, err := i.CreateIntegrationTicket(t.Context(), it)
		require.NoError(t, err)

		m.redis.On("GetDel", mock.Anything, prefix+":ticket:"+token).Return(redis.NewStringResult(stored, nil)).Once()
		got, err := i.ConsumeTicket(t.Context(), token)
		require.NoError(t, err)
		require.NotNil(t, got.Integration)
		assert.Equal(t, it, *got.Integration)
		assert.Equal(t, it.Bot, got.User)
		assert.True(t, got.Session.Zero())
	})

	t.Run("unknown, empty or malformed tickets are invalid", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("GetDel", mock.Anything, prefix+":ticket:gone").Return(redis.NewStringResult("", redis.Nil)).Once()
		m.redis.On("GetDel", mock.Anything, prefix+":ticket:bad").Return(redis.NewStringResult("nope", nil)).Once()
		m.redis.On("GetDel", mock.Anything, prefix+":ticket:badint").
			Return(redis.NewStringResult("integration:nope:1", nil)).Once()
		m.redis.On("GetDel", mock.Anything, prefix+":ticket:badnative").
			Return(redis.NewStringResult(user.String()+":native", nil)).Once()

		for _, token := range []string{"gone", "bad", "badint", "badnative", ""} {
			_, err := i.ConsumeTicket(t.Context(), token)
			require.ErrorIs(t, err, realtime.ErrInvalidTicket, token)
		}
	})
}
