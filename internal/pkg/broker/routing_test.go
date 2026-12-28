package broker_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_PublishRouted(t *testing.T) {
	userID := types.NewIDV7Random()
	workspace := types.NewIDV7Random().String()

	t.Run("a routed channel stores the routing key in the outbox", func(t *testing.T) {
		i, m := getTestInstance(t)
		m.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				testhelpers.PgxMockAnyV4{},
				testhelpers.PgxMockAnyTime{},
				broker.ChannelChat.String(),
				broker.ChannelChat.GetPriority(),
				messages.TypeUserLogin.String(),
				[]byte(`{"user_id":"`+userID.String()+`"}`),
				types.NullIDV7{},
				db.FromString(workspace),
			).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(types.NewIDV7Random(), time.Now(), nil, broker.ChannelChat.String(), uint8(20),
					messages.TypeUserLogin.String(), types.NullIDV7{}, []byte("x"), uint8(0), false,
					db.FromString(workspace), pgtype.Timestamptz{}),
			)
		m.write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))

		id, err := i.Publish(t.Context(), broker.ChannelChat, messages.NewUserLogin(userID),
			broker.WithRoutingKey(workspace))
		require.NoError(t, err)
		assert.False(t, id.Zero())
	})

	t.Run("a routed channel requires a routing key", func(t *testing.T) {
		i, _ := getTestInstance(t)
		_, err := i.Publish(t.Context(), broker.ChannelChat, messages.NewUserLogin(userID))
		require.ErrorIs(t, err, broker.ErrRoutingKey)
	})

	t.Run("other channels refuse a routing key", func(t *testing.T) {
		i, _ := getTestInstance(t)
		_, err := i.Publish(t.Context(), broker.ChannelNormal, messages.NewUserLogin(userID),
			broker.WithRoutingKey(workspace))
		require.ErrorIs(t, err, broker.ErrRoutingKey)
	})

	t.Run("an empty routing key is refused", func(t *testing.T) {
		i, _ := getTestInstance(t)
		_, err := i.Publish(t.Context(), broker.ChannelChat, messages.NewUserLogin(userID),
			broker.WithRoutingKey(""))
		require.ErrorIs(t, err, broker.ErrRoutingKey)
	})
}

func TestInstance_Flush(t *testing.T) {
	t.Run("sends the pending messages and marks them published", func(t *testing.T) {
		i, m := getTestInstance(t)
		sent, failed := types.NewIDV7Random(), types.NewIDV7Random()

		m.sender.On("Send", mock.Anything, mock.MatchedBy(func(env *messages.Envelope) bool {
			return env.ID == sent
		})).Return(nil).Once()
		m.sender.On("Send", mock.Anything, mock.MatchedBy(func(env *messages.Envelope) bool {
			return env.ID == failed
		})).Return(assert.AnError).Once()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectOutboxByIDsToSend").
			WithArgs([]types.IDV7{sent, failed}).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(sent, time.Now(), nil, broker.ChannelNormal.String(), uint8(10),
					messages.TypeUserLogin.String(),
					types.NullIDV7{}, []byte("{}"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}).
				AddRow(failed, time.Now(), nil, broker.ChannelNormal.String(), uint8(10),
					messages.TypeUserLogin.String(),
					types.NullIDV7{}, []byte("{}"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			)
		// The failed one stays in the outbox for the processor.
		m.write.ExpectExec("-- name: UpdateOutboxPublished").
			WithArgs(sent).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		i.Flush(t.Context(), sent, failed)
	})

	t.Run("nothing to flush does not touch the database", func(t *testing.T) {
		i, _ := getTestInstance(t)
		i.Flush(t.Context())
	})

	t.Run("a lookup error rolls back", func(t *testing.T) {
		i, m := getTestInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectOutboxByIDsToSend").
			WithArgs([]types.IDV7{id}).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		i.Flush(t.Context(), id)
	})
}

func TestInstance_Subscribe(t *testing.T) {
	key := types.NewIDV7Random().String()

	t.Run("only routed channels can be subscribed", func(t *testing.T) {
		i, _ := getTestInstance(t)
		require.ErrorIs(t, i.Subscribe(t.Context(), broker.ChannelNormal, key), broker.ErrNotRouted)
		require.ErrorIs(t, i.Unsubscribe(t.Context(), broker.ChannelSettings, key), broker.ErrNotRouted)
	})

	t.Run("an empty key is refused", func(t *testing.T) {
		i, _ := getTestInstance(t)
		require.ErrorIs(t, i.Subscribe(t.Context(), broker.ChannelChat, ""), broker.ErrRoutingKey)
	})

	t.Run("the broker must be started", func(t *testing.T) {
		i, _ := getTestInstance(t)
		require.ErrorIs(t, i.Subscribe(t.Context(), broker.ChannelChat, key), broker.ErrNotStarted)
	})
}

func TestInstance_HandleMessageRouted(t *testing.T) {
	env := &messages.Envelope{
		Channel:    broker.ChannelChat.String(),
		CreatedAt:  time.Now(),
		Data:       []byte(`{"user_id":"test"}`),
		ID:         types.NewIDV7Random(),
		RoutingKey: types.NewIDV7Random().String(),
		Type:       messages.TypeUserLogin,
	}

	t.Run("a message without handler is dropped, not requeued", func(t *testing.T) {
		i, m := getTestInstance(t)
		m.incoming.On("Ack").Return().Once()
		i.HandleMessage(broker.ChannelChat, m.incoming)
	})

	t.Run("a failed handler drops the message, not requeued", func(t *testing.T) {
		i, m := getTestInstance(t)
		require.NoError(t, i.RegisterHandler("failing", broker.ChannelChat, messages.TypeUserLogin,
			func(_ context.Context, _ pgx.Tx, _ *messages.Envelope) error { return assert.AnError }))
		m.incoming.On("Envelope").Return(env)
		m.incoming.On("Ack").Return().Once()
		m.write.ExpectBegin()
		m.write.ExpectRollback()

		i.HandleMessage(broker.ChannelChat, m.incoming)
	})
}
