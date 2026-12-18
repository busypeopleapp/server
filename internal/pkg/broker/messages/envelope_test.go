package messages_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_NewEnvelope(t *testing.T) {
	userID := types.NewIDV7Random()
	t.Run("happy path", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(userID),
			types.NullIDV7{},
		)
		require.NoError(t, err)
		assert.Equal(t, "test-channel", env.Channel)
		assert.False(t, env.CorrelationID.Valid)
		assert.Nil(t, env.PublishedAt)
		assert.NotZero(t, env.CreatedAt)
		assert.Equal(t, messages.TypeUserLogin, env.Type)
		assert.False(t, env.ID.Zero())
		assert.Equal(t, `{"user_id":"`+userID.String()+`"}`, string(env.Data))
	})

	t.Run("happy path with correlation id", func(t *testing.T) {
		corID := types.NewNullIDV7Random()
		env, err := messages.NewEnvelope("test-channel", messages.NewUserLogin(userID), corID)
		require.NoError(t, err)
		assert.Equal(t, "test-channel", env.Channel)
		require.NotNil(t, env.CorrelationID)
		assert.Equal(t, corID.String(), env.CorrelationID.String())
		assert.Nil(t, env.PublishedAt)
		assert.NotZero(t, env.CreatedAt)
		assert.Equal(t, messages.TypeUserLogin, env.Type)
		assert.False(t, env.ID.Zero())
		assert.Equal(t, `{"user_id":"`+userID.String()+`"}`, string(env.Data))
	})

	t.Run("cannot marshall message", func(t *testing.T) {
		env, err := messages.NewEnvelope("test-channel", MarshallErrorMessage{}, types.NullIDV7{})
		assert.Nil(t, env)
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func Test_Envelope_Validate(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		require.NoError(t, err)
		require.NoError(t, env.Validate())
	})

	t.Run("zero created at", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		require.NoError(t, err)
		env.CreatedAt = time.Time{}
		require.ErrorIs(t, env.Validate(), messages.ErrInvalidEnvelope)
		require.ErrorContains(t, env.Validate(), "missing created at")
	})

	t.Run("invalid type", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		require.NoError(t, err)
		env.Type = "invalid-type"
		require.ErrorIs(t, env.Validate(), messages.ErrInvalidEnvelope)
		require.ErrorContains(t, env.Validate(), "is not a valid Type")
	})
}

func Test_Envelope_GetAddToOutboxParams(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		require.NoError(t, err)

		params := env.GetInsertOutboxParams(1)
		require.NotNil(t, params)

		assert.Equal(t, env.ID, params.ID)
		assert.Equal(t, env.Channel, params.Channel)
		assert.Equal(t, string(env.Type), params.Type)
		assert.Equal(t, env.Data, params.Data)
		assert.Equal(t, env.CreatedAt, params.CreatedAt)
		assert.Equal(t, uint8(1), params.Priority)
		assert.Equal(t, types.NullIDV7{}, params.CorrelationID)
	})

	t.Run("happy path with correlation id", func(t *testing.T) {
		corrID := types.NewNullIDV7Random()
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			corrID,
		)
		require.NoError(t, err)

		params := env.GetInsertOutboxParams(1)
		require.NotNil(t, params)

		assert.Equal(t, env.ID, params.ID)
		assert.Equal(t, env.Channel, params.Channel)
		assert.Equal(t, string(env.Type), params.Type)
		assert.Equal(t, env.Data, params.Data)
		assert.Equal(t, env.CreatedAt, params.CreatedAt)
		assert.Equal(t, uint8(1), params.Priority)
		assert.True(t, params.CorrelationID.Valid)
		assert.Equal(t, corrID.String(), params.CorrelationID.String())
	})
}

func Test_ParseEnvelope(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		require.NoError(t, err)

		data, err := json.Marshal(env)
		require.NoError(t, err)

		parsedEnv, err := messages.ParseEnvelope(data)
		require.NoError(t, err)
		require.NotNil(t, parsedEnv)

		assert.Equal(t, env.Channel, parsedEnv.Channel)
		assert.False(t, parsedEnv.CorrelationID.Valid)
		assert.Nil(t, parsedEnv.PublishedAt)
		assert.Zero(t, parsedEnv.CreatedAt.Sub(env.CreatedAt).Seconds())
		assert.Equal(t, env.Type, parsedEnv.Type)
		assert.Equal(t, env.ID, parsedEnv.ID)
	})

	t.Run("happy path with correlation id", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NewNullIDV7Random(),
		)
		require.NoError(t, err)
		require.NotNil(t, env.CorrelationID)

		data, err := json.Marshal(env)
		require.NoError(t, err)

		parsedEnv, err := messages.ParseEnvelope(data)
		require.NoError(t, err)
		require.NotNil(t, parsedEnv)

		assert.Equal(t, env.Channel, parsedEnv.Channel)
		require.NotNil(t, parsedEnv.CorrelationID)
		assert.Equal(t, env.CorrelationID, parsedEnv.CorrelationID)
		assert.Nil(t, parsedEnv.PublishedAt)
		assert.Zero(t, parsedEnv.CreatedAt.Sub(env.CreatedAt).Seconds())
		assert.Equal(t, env.Type, parsedEnv.Type)
		assert.Equal(t, env.ID, parsedEnv.ID)
	})

	t.Run("invalid JSON", func(t *testing.T) {
		data := []byte(
			`{"channel":"test-channel","created_at":"2025-07-10T15:09:07.493376+02:00","data":"eyJ1c2VyX2lkIjoidGVzdCJ9","id":"292dde93-583e-74f1-9096-9de5d9a05261","type":"UserLogin"`,
		)
		env, err := messages.ParseEnvelope(data)
		assert.Nil(t, env)
		require.ErrorIs(t, err, messages.ErrInvalidEnvelope)
		require.ErrorContains(t, err, "failed to unmarshal json")
	})

	t.Run("invalid envelope", func(t *testing.T) {
		data := []byte(
			`{"channel":"test-channel","correlation_id":"add7b8d6-13b7-7da4-9ec4-4e259a7d3eab","data":"eyJ1c2VyX2lkIjoidGVzdCJ9","id":"292dde93-583e-74f1-9096-9de5d9a05261","type":"UserLogin"}`,
		)
		env, err := messages.ParseEnvelope(data)
		assert.Nil(t, env)
		require.ErrorIs(t, err, messages.ErrInvalidEnvelope)
		require.ErrorContains(t, err, "missing created at")
	})
}

func Test_EnvelopeFromDB(t *testing.T) {
	t.Run("simple", func(t *testing.T) {
		id := types.NewIDV7Random()
		created := time.Now()
		env := messages.EnvelopeFromDB(&repository.Outbox{
			ID:        id,
			CreatedAt: created,
			Channel:   "test-channel",
			Priority:  200,
			Type:      "type",
			Data:      []byte("coucou"),
			Retries:   1,
			Fatal:     true,
		})

		assert.Equal(t, id, env.ID)
		assert.Equal(t, created, env.CreatedAt)
		assert.Equal(t, "test-channel", env.Channel)
		assert.Equal(t, messages.Type("type"), env.Type)
		assert.Equal(t, "coucou", string(env.Data))
		assert.Nil(t, env.PublishedAt)
		assert.False(t, env.CorrelationID.Valid)
	})

	t.Run("with a correlation ID", func(t *testing.T) {
		envID := types.NewIDV7Random()
		corrID := types.NewNullIDV7Random()
		created := time.Now()
		env := messages.EnvelopeFromDB(&repository.Outbox{
			ID:            envID,
			CreatedAt:     created,
			Channel:       "test-channel",
			Priority:      200,
			Type:          "type",
			Data:          []byte("coucou"),
			Retries:       1,
			Fatal:         true,
			CorrelationID: corrID,
		})

		assert.Equal(t, envID, env.ID)
		assert.Equal(t, created, env.CreatedAt)
		assert.Equal(t, "test-channel", env.Channel)
		assert.Equal(t, messages.Type("type"), env.Type)
		assert.Equal(t, "coucou", string(env.Data))
		assert.Nil(t, env.PublishedAt)
		require.NotNil(t, env.CorrelationID)
		assert.Equal(t, corrID, env.CorrelationID)
	})

	t.Run("with a publish time", func(t *testing.T) {
		id := types.NewIDV7Random()
		created := time.Now()
		publishedAt := time.Now().Add(10 * time.Second)
		env := messages.EnvelopeFromDB(&repository.Outbox{
			ID:          id,
			CreatedAt:   created,
			Channel:     "test-channel",
			Priority:    200,
			Type:        "type",
			Data:        []byte("coucou"),
			Retries:     1,
			Fatal:       true,
			PublishedAt: db.FromTimePTR(&publishedAt),
		})

		assert.Equal(t, id, env.ID)
		assert.Equal(t, created, env.CreatedAt)
		assert.Equal(t, "test-channel", env.Channel)
		assert.Equal(t, messages.Type("type"), env.Type)
		assert.Equal(t, "coucou", string(env.Data))
		assert.False(t, env.CorrelationID.Valid)
		require.NotNil(t, env.PublishedAt)
		assert.Equal(t, publishedAt, *env.PublishedAt)
	})
}

func Test_FromEnvelope(t *testing.T) {
	userID := types.NewIDV7Random()
	t.Run("happy path", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(userID),
			types.NullIDV7{},
		)
		require.NoError(t, err)

		msg, err := messages.FromEnvelope[*messages.UserLogin](env)
		require.NoError(t, err)
		require.NotNil(t, msg)

		assert.Equal(t, userID, msg.UserID)
	})

	t.Run("bad type", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		require.NoError(t, err)

		msg, err := messages.FromEnvelope[*messages.UserLogout](env)
		assert.Nil(t, msg)
		require.Error(t, err)
		require.ErrorIs(t, err, messages.ErrUnexpectedMessageType)
		require.ErrorContains(t, err, "expected UserLogout got UserLogin")
	})

	t.Run("failed to unmarshal", func(t *testing.T) {
		env, err := messages.NewEnvelope(
			"test-channel",
			messages.NewUserLogin(types.NewIDV7Random()),
			types.NullIDV7{},
		)
		env.Data = []byte("invalid data")
		require.NoError(t, err)

		msg, err := messages.FromEnvelope[*messages.UserLogin](env)
		assert.Nil(t, msg)
		require.Error(t, err)
		require.ErrorIs(t, err, messages.ErrInvalidMessage)
		require.ErrorContains(t, err, "failed to unmarshal message")
	})
}

type MarshallErrorMessage struct{}

func (u MarshallErrorMessage) GetType() messages.Type {
	return messages.TypeUserLogin
}

func (u MarshallErrorMessage) MarshalJSON() ([]byte, error) {
	return nil, assert.AnError
}
