package broker_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestBroker_SaveToOutbox(t *testing.T) {
	i, mocks := getTestInstance(t)

	msgID := types.NewIDV7Random()
	createdAt := time.Now()
	corrID := types.NewNullIDV7Random()

	t.Run("happy path without correlation id", func(t *testing.T) {
		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				msgID,
				createdAt,
				broker.ChannelNormal.String(),
				uint8(0),
				messages.TypeUserLogin.String(),
				[]byte("test_data"),
				types.NullIDV7{},
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(msgID, createdAt, nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), types.NullIDV7{}, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).Times(1)
		mocks.write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))

		saved := metric(t, "bp_broker_outbox_saved_total", "channel", "Normal")
		err := i.SaveToOutbox(
			t.Context(),
			&messages.Envelope{
				Channel:   string(broker.ChannelNormal),
				Type:      messages.TypeUserLogin,
				Data:      []byte("test_data"),
				ID:        msgID,
				CreatedAt: createdAt,
			},
			0,
		)
		require.NoError(t, err)
		assert.InDelta(t, saved+1, metric(t, "bp_broker_outbox_saved_total", "channel", "Normal"), 0)
	})

	t.Run("happy path with correlation id", func(t *testing.T) {
		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				msgID,
				createdAt,
				broker.ChannelNormal.String(),
				uint8(0),
				messages.TypeUserLogin.String(),
				[]byte("test_data"),
				corrID,
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(msgID, createdAt, nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).Times(1)
		mocks.write.ExpectExec("-- name: NotifyOutbox").WillReturnResult(pgxmock.NewResult("SELECT", 1))

		err := i.SaveToOutbox(
			t.Context(),
			&messages.Envelope{
				Channel:       string(broker.ChannelNormal),
				Type:          messages.TypeUserLogin,
				CorrelationID: corrID,
				Data:          []byte("test_data"),
				ID:            msgID,
				CreatedAt:     createdAt,
			},
			0,
		)
		require.NoError(t, err)
	})

	t.Run("invalid envelope", func(t *testing.T) {
		err := i.SaveToOutbox(
			t.Context(),
			&messages.Envelope{
				Channel: string(broker.ChannelNormal),
				Type:    messages.TypeUserLogin,
				Data:    []byte("test_data"),
				ID:      msgID,
			},
			0,
		)
		require.Error(t, err)
		require.ErrorIs(t, err, messages.ErrInvalidEnvelope)
	})

	t.Run("invalid channel", func(t *testing.T) {
		err := i.SaveToOutbox(
			t.Context(),
			&messages.Envelope{
				Channel:   "blah",
				Type:      messages.TypeUserLogin,
				Data:      []byte("test_data"),
				ID:        msgID,
				CreatedAt: createdAt,
			},
			0,
		)
		require.ErrorIs(t, err, broker.ErrInvalidChannel)
	})

	t.Run("database error", func(t *testing.T) {
		mocks.write.ExpectQuery("-- name: InsertOutbox").
			WithArgs(
				msgID,
				createdAt,
				broker.ChannelNormal.String(),
				uint8(0),
				messages.TypeUserLogin.String(),
				[]byte("test_data"),
				types.NullIDV7{},
				pgtype.Text{},
			).
			Times(1).
			WillReturnError(assert.AnError)

		err := i.SaveToOutbox(
			t.Context(),
			&messages.Envelope{
				Channel:   string(broker.ChannelNormal),
				Type:      messages.TypeUserLogin,
				Data:      []byte("test_data"),
				ID:        msgID,
				CreatedAt: createdAt,
			},
			0,
		)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestBroker_ProcessOutbox(t *testing.T) {
	i, mocks := getTestInstance(t)

	t.Run("happy path no new messages", func(t *testing.T) {
		mocks.write.ExpectBegin().Times(1)
		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows(outboxColumns)).
			Times(1)
		mocks.write.ExpectCommit().Times(1)

		i.ProcessOutbox(t.Context(), 10, 1)
	})

	t.Run("happy path with message sent", func(t *testing.T) {
		idNewMsg := types.NewIDV7Random()
		corrID := types.NewNullIDV7Random()

		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return env.ID.String() == idNewMsg.String() &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					env.CorrelationID.String() == corrID.String() &&
					string(env.Data) == "test_data"
			}),
		).Return(nil).Once()

		mocks.write.ExpectBegin().Times(1)
		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(idNewMsg, time.Now(), nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).
			Times(1)

		mocks.write.ExpectExec("-- name: UpdateOutboxPublished").
			WithArgs(idNewMsg).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)

		mocks.write.ExpectCommit().Times(1)

		sent := metric(t, "bp_broker_outbox_sent_total", "channel", "Normal", "via", "processor")
		i.ProcessOutbox(t.Context(), 10, 1)
		assert.InDelta(t, sent+1, metric(t, "bp_broker_outbox_sent_total", "channel", "Normal", "via", "processor"), 0)
	})

	t.Run("should set failed with retry if non permanent error and retries < maxretries", func(t *testing.T) {
		idNewMsg := types.NewIDV7Random()
		corrID := types.NewNullIDV7Random()

		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return env.ID.String() == idNewMsg.String() &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					env.CorrelationID.String() == corrID.String() &&
					string(env.Data) == "test_data"
			}),
		).Return(errors.New("something")).Once()

		mocks.write.ExpectBegin().Times(1)

		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(idNewMsg, time.Now(), nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).
			Times(1)

		mocks.write.ExpectExec("-- name: UpdateOutboxRetry").
			WithArgs(float64(10), idNewMsg).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)

		mocks.write.ExpectCommit().Times(1)

		retries := metric(t, "bp_broker_outbox_retries_total", "channel", "Normal")
		i.ProcessOutbox(t.Context(), 10, 1)
		assert.InDelta(t, retries+1, metric(t, "bp_broker_outbox_retries_total", "channel", "Normal"), 0)
	})

	t.Run("should set failed with fatal if non permanent error and retries > maxretries", func(t *testing.T) {
		idNewMsg := types.NewIDV7Random()
		corrID := types.NewNullIDV7Random()

		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return env.ID.String() == idNewMsg.String() &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					env.CorrelationID.String() == corrID.String() &&
					string(env.Data) == "test_data"
			}),
		).Return(errors.New("something")).Once()

		mocks.write.ExpectBegin().Times(1)

		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(idNewMsg, time.Now(), nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(1), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).
			Times(1)

		mocks.write.ExpectExec("-- name: UpdateOutboxFatal").
			WithArgs(idNewMsg).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)

		mocks.write.ExpectCommit().Times(1)

		failed := metric(t, "bp_broker_outbox_failed_total", "channel", "Normal", "reason", "max_retries")
		i.ProcessOutbox(t.Context(), 10, 1)
		assert.InDelta(
			t,
			failed+1,
			metric(t, "bp_broker_outbox_failed_total", "channel", "Normal", "reason", "max_retries"),
			0,
		)
	})

	t.Run("should set failed with fatal if permanent error and retries < maxretries", func(t *testing.T) {
		idNewMsg := types.NewIDV7Random()
		corrID := types.NewNullIDV7Random()

		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return env.ID.String() == idNewMsg.String() &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					env.CorrelationID.String() == corrID.String() &&
					string(env.Data) == "test_data"
			}),
		).Return(broker.ErrPermanent).Once()

		mocks.write.ExpectBegin().Times(1)

		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(idNewMsg, time.Now(), nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).
			Times(1)

		mocks.write.ExpectExec("-- name: UpdateOutboxFatal").
			WithArgs(idNewMsg).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)

		mocks.write.ExpectCommit().Times(1)

		failed := metric(t, "bp_broker_outbox_failed_total", "channel", "Normal", "reason", "permanent")
		i.ProcessOutbox(t.Context(), 10, 1)
		assert.InDelta(
			t,
			failed+1,
			metric(t, "bp_broker_outbox_failed_total", "channel", "Normal", "reason", "permanent"),
			0,
		)
	})

	t.Run("fail to BEGIN do nothing", func(t *testing.T) {
		mocks.write.ExpectBegin().Times(1).WillReturnError(errors.New("failed to begin transaction"))

		i.ProcessOutbox(t.Context(), 10, 1)
	})

	t.Run("failed to get messages rollbacks", func(t *testing.T) {
		mocks.write.ExpectBegin().Times(1)

		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			Times(1).
			WillReturnError(errors.New("failed to query messages"))

		mocks.write.ExpectRollback().Times(1)

		i.ProcessOutbox(t.Context(), 10, 1)
	})

	t.Run("fails to update message rollbacks", func(t *testing.T) {
		idNewMsg := types.NewIDV7Random()
		corrID := types.NewNullIDV7Random()

		mocks.sender.On(
			"Send",
			t.Context(),
			mock.MatchedBy(func(env *messages.Envelope) bool {
				return env.ID == idNewMsg &&
					env.Channel == broker.ChannelNormal.String() &&
					env.Type == messages.TypeUserLogin &&
					env.CorrelationID.String() == corrID.String() &&
					string(env.Data) == "test_data"
			}),
		).Return(nil).Once()

		mocks.write.ExpectBegin().Times(1)
		mocks.write.ExpectQuery("-- name: SelectOutboxToSend").
			WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows(outboxColumns).
				AddRow(idNewMsg, time.Now(), nil, broker.ChannelNormal.String(), uint8(0), messages.TypeUserLogin.String(), corrID, []byte("test_data"), uint8(0), false, pgtype.Text{}, pgtype.Timestamptz{}),
			).
			Times(1)
		mocks.write.ExpectExec("-- name: UpdateOutboxPublished").
			WithArgs(idNewMsg).
			Times(1).
			WillReturnError(errors.New("failed to update message"))
		mocks.write.ExpectRollback().Times(1)

		i.ProcessOutbox(t.Context(), 10, 1)
	})
}

// metric is the value of a series of a metric, by label name and value.
func metric(t *testing.T, name string, labels ...string) float64 {
	t.Helper()
	m := map[string]string{}
	for k := 0; k+1 < len(labels); k += 2 {
		m[labels[k]] = labels[k+1]
	}
	return testhelpers.MetricValue(t, name, m)
}
