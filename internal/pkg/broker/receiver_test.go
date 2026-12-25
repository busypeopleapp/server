package broker_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	brokerMocks "busypeople.tech/server/testhelpers/mocks/internals/broker"
)

func TestInstance_RegisterHandler(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i := broker.New(nil, zap.NewNop())

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error {
				return nil
			},
		)
		require.NoError(t, err)
	})

	t.Run("cannot register twice the same handler", func(t *testing.T) {
		i := broker.New(nil, zap.NewNop())

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error {
				return nil
			},
		)
		require.NoError(t, err)

		err = i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error {
				return nil
			},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "already registered")
	})
}

func TestInstance_UnregisterHandler(t *testing.T) {
	i, mocks := getTestInstance(t)

	env := &messages.Envelope{
		Channel:       broker.ChannelNormal.String(),
		CorrelationID: types.NewNullIDV7Random(),
		CreatedAt:     time.Now(),
		Data:          []byte(`{"user_id":"test"}`),
		ID:            types.NewIDV7Random(),
		Type:          messages.TypeUserLogin,
	}

	t.Run("unregistered handler is not called", func(t *testing.T) {
		t.Cleanup(func() {
			i.UnregisterHandlers()
		})

		var called atomic.Bool

		err := i.RegisterHandler(
			"to_remove",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error {
				called.Store(true)
				return nil
			},
		)
		require.NoError(t, err)

		i.UnregisterHandler("to_remove", broker.ChannelNormal, messages.TypeUserLogin)

		mocks.incoming.On("Envelope").Return(env)
		mocks.incoming.On("Nack").Return()

		i.HandleMessage(broker.ChannelNormal, mocks.incoming)

		assert.False(t, called.Load(), "unregistered handler should not be called")
	})

	t.Run("unregister non-existent handler is a no-op", func(_ *testing.T) {
		i.UnregisterHandler("does_not_exist", broker.ChannelNormal, messages.TypeUserLogin)
	})

	t.Run("unregister from non-existent channel is a no-op", func(_ *testing.T) {
		i.UnregisterHandler("does_not_exist", broker.ChannelHigh, messages.TypeUserLogin)
	})
}

func TestInstance_HandleMessage(t *testing.T) {
	i, mocks := getTestInstance(t)

	env := &messages.Envelope{
		Channel:       broker.ChannelNormal.String(),
		CorrelationID: types.NewNullIDV7Random(),
		CreatedAt:     time.Now(),
		Data:          []byte(`{"user_id":"test"}`),
		ID:            types.NewIDV7Random(),
		PublishedAt:   new(time.Now()),
		Type:          messages.TypeUserLogin,
	}

	t.Run("happy path", func(t *testing.T) {
		t.Cleanup(func() {
			i.UnregisterHandlers()
		})

		mocks.write.ExpectBegin()
		mocks.write.ExpectCommit()

		mocks.incoming.On("Envelope").Return(env)
		mocks.incoming.On("Ack").Return()

		handlersCalls := new(uint64(0))

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlersCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return nil
			},
		)
		require.NoError(t, err)

		err = i.RegisterHandler(
			"test_handler2",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlersCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return nil
			},
		)
		require.NoError(t, err)

		handled := testhelpers.WatchMetric(t, "bp_broker_messages_handled_total",
			"channel", "Normal", "type", "UserLogin", "result", "ok")
		timed := testhelpers.WatchMetric(t, "bp_broker_messages_handler_duration_seconds",
			"channel", "Normal", "type", "UserLogin")
		i.HandleMessage(broker.ChannelNormal, mocks.incoming)
		handled(1)
		timed(1)

		assert.Equal(t, uint64(2), atomic.LoadUint64(handlersCalls), "all handlers should be called")
	})

	t.Run("channel has no handler", func(_ *testing.T) {
		mocks.incoming.On("Nack").Return()
		i.HandleMessage(broker.ChannelNormal, mocks.incoming)
	})

	t.Run("message has no handler", func(t *testing.T) {
		t.Cleanup(func() {
			i.UnregisterHandlers()
		})

		mocks.incoming.On("Envelope").Return(env)
		mocks.incoming.On("Nack").Return()

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogout,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error {
				return nil
			},
		)
		require.NoError(t, err)

		i.HandleMessage(broker.ChannelNormal, mocks.incoming)
	})

	t.Run("at least one of the handler failed", func(t *testing.T) {
		t.Cleanup(func() {
			i.UnregisterHandlers()
		})

		mocks.write.ExpectBegin()
		mocks.write.ExpectRollback()

		mocks.incoming.On("Envelope").Return(env)
		mocks.incoming.On("Nack").Return()

		handlerCalls := new(uint64(0))

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlerCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return nil
			},
		)
		require.NoError(t, err)

		err = i.RegisterHandler(
			"test_handler2",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlerCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return assert.AnError
			},
		)
		require.NoError(t, err)

		err = i.RegisterHandler(
			"test_handler3",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlerCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return nil
			},
		)
		require.NoError(t, err)

		failed := testhelpers.WatchMetric(t, "bp_broker_messages_handled_total",
			"channel", "Normal", "type", "UserLogin", "result", "error")
		timed := testhelpers.WatchMetric(t, "bp_broker_messages_handler_duration_seconds",
			"channel", "Normal", "type", "UserLogin")
		i.HandleMessage(broker.ChannelNormal, mocks.incoming)
		failed(1)
		timed(1)

		assert.GreaterOrEqual(t, atomic.LoadUint64(handlerCalls), uint64(1), "at least one handler should be called")
	})

	t.Run("failed to begin transaction", func(t *testing.T) {
		t.Cleanup(func() {
			i.UnregisterHandlers()
		})

		mocks.write.ExpectBegin().WillReturnError(assert.AnError)

		mocks.incoming.On("Envelope").Return(env)
		mocks.incoming.On("Nack").Return()

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error {
				t.Error("this handler should not be called")
				return nil
			},
		)
		require.NoError(t, err)

		i.HandleMessage(broker.ChannelNormal, mocks.incoming)
	})

	t.Run("fail to commit", func(t *testing.T) {
		t.Cleanup(func() {
			i.UnregisterHandlers()
		})

		mocks.write.ExpectBegin()
		mocks.write.ExpectCommit().WillReturnError(assert.AnError)

		mocks.incoming.On("Envelope").Return(env)
		mocks.incoming.On("Nack").Return()

		handlersCalls := new(uint64(0))

		err := i.RegisterHandler(
			"test_handler",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlersCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return nil
			},
		)
		require.NoError(t, err)

		err = i.RegisterHandler(
			"test_handler2",
			broker.ChannelNormal,
			messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, receivedEnv *messages.Envelope) error {
				atomic.AddUint64(handlersCalls, 1)
				assert.Equal(t, env, receivedEnv)
				return nil
			},
		)
		require.NoError(t, err)

		i.HandleMessage(broker.ChannelNormal, mocks.incoming)

		assert.Equal(t, uint64(2), atomic.LoadUint64(handlersCalls), "all handlers should be called")
	})
}

func TestInstance_Drain(t *testing.T) {
	i, mocks := getTestInstance(t)
	env := &messages.Envelope{ID: types.NewIDV7Random(), Type: messages.TypeUserLogin}
	mocks.write.ExpectBegin()
	mocks.write.ExpectCommit()
	mocks.incoming.On("Envelope").Return(env)
	mocks.incoming.On("Ack").Return().Once()

	handling, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	require.NoError(t, i.RegisterHandler("slow", broker.ChannelNormal, messages.TypeUserLogin,
		func(context.Context, pgx.Tx, *messages.Envelope) error {
			calls.Add(1)
			close(handling)
			<-release
			return nil
		}))
	go i.HandleMessage(broker.ChannelNormal, mocks.incoming)
	<-handling

	// The message being handled is waited for.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, i.Drain(ctx), context.DeadlineExceeded)

	// Another one is neither handled nor settled: it would come back.
	held := brokerMocks.NewIncoming(t)
	go i.HandleMessage(broker.ChannelNormal, held)

	close(release)
	require.NoError(t, i.Drain(t.Context()))
	time.Sleep(20 * time.Millisecond)
	assert.EqualValues(t, 1, calls.Load())
}
