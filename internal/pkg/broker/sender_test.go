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
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var outboxColumns = []string{
	"id",
	"created_at",
	"published_at",
	"channel",
	"priority",
	"type",
	"correlation_id",
	"data",
	"retries",
	"fatal",
	"routing_key",
	"retry_at",
}

func TestInstance_Publish(t *testing.T) {
	i, mocks := getTestInstance(t)
	userID := types.NewIDV7Random()
	msgID := types.NewIDV7Random()
	createdAt := time.Now()

	t.Run("without any option", func(t *testing.T) {
		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				testhelpers.PgxMockAnyV4{},
				testhelpers.PgxMockAnyTime{},
				broker.ChannelNormal.String(),
				broker.ChannelNormal.GetPriority(),
				messages.TypeUserLogin.String(),
				[]byte(`{"user_id":"`+userID.String()+`"}`),
				types.NullIDV7{},
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(msgID, createdAt, nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), types.NullIDV7{}, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).Times(1)
		mocks.write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))

		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
		)
		require.NoError(t, err)
		assert.False(t, createdID.Zero())
	})

	t.Run("with a correlation id", func(t *testing.T) {
		corrID := types.NewNullIDV7Random()
		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				testhelpers.PgxMockAnyV4{},
				testhelpers.PgxMockAnyTime{},
				broker.ChannelNormal.String(),
				broker.ChannelNormal.GetPriority(),
				messages.TypeUserLogin.String(),
				[]byte(`{"user_id":"`+userID.String()+`"}`),
				corrID,
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(msgID, createdAt, nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).Times(1)
		mocks.write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))

		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
			broker.WithCorrelationID(corrID.IDV7),
		)
		require.NoError(t, err)
		assert.False(t, createdID.Zero())
	})

	t.Run("with a immediate sending", func(t *testing.T) {
		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return !env.ID.Zero() &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					!env.CorrelationID.Valid &&
					string(env.Data) == `{"user_id":"`+userID.String()+`"}`
			}),
		).Return(nil).Once()

		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
			broker.WithImmediate(),
		)
		require.NoError(t, err)
		assert.False(t, createdID.Zero())
	})

	t.Run("with a tx", func(t *testing.T) {
		mocks.write.ExpectBegin().Times(1)
		tx, err := mocks.write.Begin(t.Context())
		require.NoError(t, err)

		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				testhelpers.PgxMockAnyV4{},
				testhelpers.PgxMockAnyTime{},
				broker.ChannelNormal.String(),
				broker.ChannelNormal.GetPriority(),
				messages.TypeUserLogin.String(),
				[]byte(`{"user_id":"`+userID.String()+`"}`),
				types.NullIDV7{},
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(msgID, createdAt, nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), types.NullIDV7{}, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).Times(1)
		mocks.write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))

		createdID, errPublish := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
			broker.WithTX(tx),
		)
		require.NoError(t, errPublish)
		assert.False(t, createdID.Zero())
	})

	t.Run("failed applying option", func(t *testing.T) {
		opt := func(_ *broker.PublishOptions) error {
			return assert.AnError
		}
		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
			opt,
		)
		require.ErrorIs(t, err, broker.ErrPublish)
		require.ErrorIs(t, err, assert.AnError)
		assert.True(t, createdID.Zero())
	})

	t.Run("failed to create envelope", func(t *testing.T) {
		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			&SenderBogusMessage{},
		)
		require.ErrorIs(t, err, broker.ErrPublish)
		require.ErrorIs(t, err, assert.AnError)
		assert.True(t, createdID.Zero())
	})

	t.Run("failed to immediate send", func(t *testing.T) {
		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return !env.ID.Zero() &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					!env.CorrelationID.Valid &&
					string(env.Data) == `{"user_id":"`+userID.String()+`"}`
			}),
		).Return(assert.AnError).Once()

		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
			broker.WithImmediate(),
		)
		require.ErrorIs(t, err, broker.ErrPublish)
		require.ErrorIs(t, err, assert.AnError)
		assert.True(t, createdID.Zero())
	})

	t.Run("failed to add to outbox", func(t *testing.T) {
		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				testhelpers.PgxMockAnyV4{},
				testhelpers.PgxMockAnyTime{},
				broker.ChannelNormal.String(),
				broker.ChannelNormal.GetPriority(),
				messages.TypeUserLogin.String(),
				[]byte(`{"user_id":"`+userID.String()+`"}`),
				types.NullIDV7{},
				pgtype.Text{},
			).
			Times(1).
			WillReturnError(assert.AnError)

		createdID, err := i.Publish(
			t.Context(),
			broker.ChannelNormal,
			messages.NewUserLogin(userID),
		)
		require.ErrorIs(t, err, broker.ErrPublish)
		require.ErrorIs(t, err, assert.AnError)
		assert.True(t, createdID.Zero())
	})
}

func TestInstance_Publish_AutoCorrelationFromRequestID(t *testing.T) {
	i, mocks := getTestInstance(t)
	userID := types.NewIDV7Random()
	reqID := types.NewIDV7Random()

	ctx := testhelpers.RequestIDContext(t.Context(), t, reqID)

	mocks.sender.On(
		"Send",
		ctx,
		mock.MatchedBy(func(env *messages.Envelope) bool {
			return !env.ID.Zero() &&
				env.Channel == broker.ChannelNormal.String() &&
				env.Type == messages.TypeUserLogin &&
				env.CorrelationID.Valid &&
				env.CorrelationID.IDV7 == reqID
		}),
	).Return(nil).Once()

	createdID, err := i.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewUserLogin(userID),
		broker.WithImmediate(),
	)
	require.NoError(t, err)
	assert.False(t, createdID.Zero())
}

func TestInstance_Publish_ExplicitCorrelationOverridesRequestID(t *testing.T) {
	i, mocks := getTestInstance(t)
	userID := types.NewIDV7Random()
	reqID := types.NewIDV7Random()
	explicitCorrID := types.NewIDV7Random()

	ctx := testhelpers.RequestIDContext(t.Context(), t, reqID)

	mocks.sender.On(
		"Send",
		ctx,
		mock.MatchedBy(func(env *messages.Envelope) bool {
			return env.CorrelationID.Valid &&
				env.CorrelationID.IDV7 == explicitCorrID
		}),
	).Return(nil).Once()

	createdID, err := i.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewUserLogin(userID),
		broker.WithImmediate(),
		broker.WithCorrelationID(explicitCorrID),
	)
	require.NoError(t, err)
	assert.False(t, createdID.Zero())
}

func TestInstance_Publish_ImmediateInvalidChannel(t *testing.T) {
	dbDriver, _, _ := testhelpers.GetTestDB(t)
	i := broker.New(dbDriver, zap.NewNop())

	createdID, err := i.Publish(
		t.Context(),
		broker.Channel("invalid"),
		messages.NewUserLogin(types.NewIDV7Random()),
		broker.WithImmediate(),
	)
	require.ErrorIs(t, err, broker.ErrPublish)
	require.ErrorIs(t, err, broker.ErrInvalidChannel)
	assert.True(t, createdID.Zero())
}

func TestInstance_Publish_ImmediateNoSender(t *testing.T) {
	dbDriver, _, _ := testhelpers.GetTestDB(t)
	i := broker.New(dbDriver, zap.NewNop())

	createdID, err := i.Publish(
		t.Context(),
		broker.ChannelNormal,
		messages.NewUserLogin(types.NewIDV7Random()),
		broker.WithImmediate(),
	)
	require.ErrorIs(t, err, broker.ErrPublish)
	require.ErrorIs(t, err, broker.ErrPermanent)
	assert.True(t, createdID.Zero())
}

func TestInstance_RegisterSender(t *testing.T) {
	i, mocks := getTestInstance(t)

	err := i.RegisterSender(broker.ChannelNormal, mocks.sender)
	require.Error(t, err)
	require.ErrorContains(t, err, "already registered")
}

type SenderBogusMessage struct {
}

// TypeUserLogin is the type of the UserLogin message.
func (m *SenderBogusMessage) GetType() messages.Type {
	return "bogus_type"
}

// MarshalJSON implements the [json.Marshaler] interface for SenderBogusMessage.
func (m *SenderBogusMessage) MarshalJSON() ([]byte, error) {
	return nil, assert.AnError
}

func TestInstance_SetRecorder(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("records a message in its transaction, before the outbox", func(t *testing.T) {
		i, m := getTestInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		var recorded types.IDV7
		i.SetRecorder(func(_ context.Context, got pgx.Tx, env *messages.Envelope) error {
			assert.Equal(t, tx, got)
			assert.Equal(t, messages.TypeUserLogin, env.Type)
			recorded = env.ID
			return assert.AnError
		})
		// Its failure fails the publication: nothing goes to the outbox.
		_, err = i.Publish(t.Context(), broker.ChannelNormal, messages.NewUserLogin(user), broker.WithTX(tx))
		require.ErrorIs(t, err, assert.AnError)
		assert.False(t, recorded.Zero())
	})

	t.Run("an immediate message is not recorded", func(t *testing.T) {
		i, m := getTestInstance(t)
		i.SetRecorder(func(context.Context, pgx.Tx, *messages.Envelope) error {
			t.Error("recorded")
			return nil
		})
		m.sender.On("Send", mock.Anything, mock.Anything).Return(nil).Once()
		_, err := i.Publish(t.Context(), broker.ChannelNormal, messages.NewUserLogin(user), broker.WithImmediate())
		require.NoError(t, err)
	})
}
