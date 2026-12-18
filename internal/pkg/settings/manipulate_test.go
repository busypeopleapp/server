package settings_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Set(t *testing.T) {
	i, mocks := getInstance(t)

	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Category:    testCategory,
			Key:         key,
			Title:       "a title",
			Default:     time.Second,
			Description: "toto",
		},
	)
	require.NoError(t, err)

	keySentitive := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err = settings.Register(
		settings.RegisterParams{
			Category:    testCategory,
			Key:         keySentitive,
			Title:       "a title",
			Default:     "coucou",
			Description: "toto",
			Sensitive:   true,
		},
	)
	require.NoError(t, err)

	t.Run("happy path", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				db.FromString("60000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(t.Context(), t, mocks, key)
		expectAdminLogSet(t.Context(), t, mocks, key, nil, map[string]string{"value": "60000000000"})
		mocks.write.ExpectCommit()
		expectCacheInvalidate(t.Context(), t, mocks, key)

		changed := testhelpers.WatchMetric(t, "bp_settings_changes_total", "category", string(testCategory))
		err = i.Set(t.Context(), testCategory, key, time.Minute)
		require.NoError(t, err)
		changed(1)
	})

	t.Run("happy path on sensitive value", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(keySentitive),
				&sensitiveValue{t, "blah2", i},
				repository.SettingTypeString,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(t.Context(), t, mocks, keySentitive)
		expectAdminLogSet(t.Context(), t, mocks, keySentitive, nil, map[string]string{"sensitive": "true"})
		mocks.write.ExpectCommit()
		expectCacheInvalidate(t.Context(), t, mocks, keySentitive)

		err = i.Set(t.Context(), testCategory, keySentitive, "blah2")
		require.NoError(t, err)
	})

	t.Run("upsert error rolls back the transaction", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				db.FromString("60000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnError(assert.AnError)
		mocks.write.ExpectRollback()

		err = i.Set(t.Context(), testCategory, key, time.Minute)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to set setting in database")
	})

	t.Run("broker publish error rolls back the transaction", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				db.FromString("60000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		mocks.broker.On("Publish",
			t.Context(),
			mock.Anything,
			mock.Anything,
			mock.Anything,
		).Return(types.IDV7{}, assert.AnError).Once()
		mocks.write.ExpectRollback()

		err = i.Set(t.Context(), testCategory, key, time.Minute)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to publish settings updated message")
	})

	t.Run("admin log error rolls back the transaction", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				db.FromString("60000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(t.Context(), t, mocks, key)
		mocks.adminLogs.On("Create",
			t.Context(),
			mock.Anything,
			mock.Anything,
		).Return(nil, assert.AnError).Once()
		mocks.write.ExpectRollback()

		err = i.Set(t.Context(), testCategory, key, time.Minute)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to create admin log entry")
	})

	t.Run("commit error is reported", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				db.FromString("60000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(t.Context(), t, mocks, key)
		expectAdminLogSet(t.Context(), t, mocks, key, nil)
		mocks.write.ExpectCommit().WillReturnError(assert.AnError)
		mocks.write.ExpectRollback()

		err = i.Set(t.Context(), testCategory, key, time.Minute)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to commit transaction")
	})

	t.Run("begin error short-circuits", func(t *testing.T) {
		mocks.write.ExpectBegin().WillReturnError(assert.AnError)

		err = i.Set(t.Context(), testCategory, key, time.Minute)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to begin transaction")
	})

	t.Run("no such key", func(t *testing.T) {
		rand := strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")
		err = i.Set(t.Context(), testCategory, settings.Key(rand), time.Minute)
		require.ErrorIs(t, err, settings.ErrUnknown)
		require.ErrorContains(t, err, rand)
	})

	t.Run("unhandled value", func(t *testing.T) {
		err = i.Set(t.Context(), testCategory, key, struct{ Hello string }{"world"})
		require.ErrorIs(t, err, settings.ErrInvalidValue)
		require.ErrorIs(t, err, settings.ErrUnhandledType)
	})

	t.Run("invalid value", func(t *testing.T) {
		err = i.Set(t.Context(), testCategory, key, "hello")
		require.ErrorIs(t, err, settings.ErrInvalidValue)
		require.ErrorContains(t, err, "expected setting type duration, got string")
	})

	t.Run("validator", func(t *testing.T) {
		calls := new(uint64(0))
		validatorKey := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
		errRegister := settings.Register(
			settings.RegisterParams{
				Category:    testCategory,
				Key:         validatorKey,
				Title:       "a title",
				Default:     time.Second,
				Description: "toto",
				Validator: func(ctx context.Context, _ *settings.Instance, value any) error {
					atomic.AddUint64(calls, 1)
					assert.Equal(t, t.Context(), ctx)
					if v, ok := value.(time.Duration); ok && v <= time.Second {
						return assert.AnError
					}
					return nil
				},
			},
		)
		require.NoError(t, errRegister)

		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(validatorKey),
				db.FromString("2000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(t.Context(), t, mocks, validatorKey)
		expectAdminLogSet(t.Context(), t, mocks, validatorKey, nil)
		mocks.write.ExpectCommit()
		expectCacheInvalidate(t.Context(), t, mocks, validatorKey)

		require.NoError(t, i.Set(t.Context(), testCategory, validatorKey, 2*time.Second))
		assert.Equal(t, uint64(1), atomic.LoadUint64(calls))

		errSet := i.Set(t.Context(), testCategory, validatorKey, time.Second)
		require.Equal(t, uint64(2), atomic.LoadUint64(calls))
		require.ErrorIs(t, errSet, settings.ErrInvalidValue)
		require.ErrorContains(t, errSet, "validator failed")
		require.ErrorIs(t, errSet, assert.AnError)
	})

	t.Run("set to default sets null value", func(t *testing.T) {
		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				pgtype.Text{},
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(t.Context(), t, mocks, key)
		expectAdminLogSet(t.Context(), t, mocks, key, nil)
		mocks.write.ExpectCommit()
		expectCacheInvalidate(t.Context(), t, mocks, key)

		err = i.Set(t.Context(), testCategory, key, time.Second)
		require.NoError(t, err)
	})

	t.Run("admin id is taken from authctx user", func(t *testing.T) {
		usr := testhelpers.GetTestUser(t)
		adminID := usr.ID()
		ctx := authctx.WithUser(t.Context(), usr)

		mocks.write.ExpectBegin()
		mocks.write.ExpectExec("-- name: UpsertSetting").
			WithArgs(
				"test."+string(key),
				db.FromString("60000000000"),
				repository.SettingTypeDuration,
			).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerSet(ctx, t, mocks, key)
		expectAdminLogSet(ctx, t, mocks, key, &adminID)
		mocks.write.ExpectCommit()
		expectCacheInvalidate(ctx, t, mocks, key)

		require.NoError(t, i.Set(ctx, testCategory, key, time.Minute))
	})
}

func Test_Instance_get(t *testing.T) {
	i, mocks := getInstance(t)

	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Category:    testCategory,
			Key:         key,
			Title:       "a title",
			Default:     time.Second,
			Description: "toto",
		},
	)
	require.NoError(t, err)

	keySentitive := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err = settings.Register(
		settings.RegisterParams{
			Category:    testCategory,
			Key:         keySentitive,
			Title:       "a title",
			Default:     "coucou",
			Description: "toto",
			Sensitive:   true,
		},
	)
	require.NoError(t, err)

	t.Run("happy path", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			ptr, ok := args.Get(2).(**repository.Setting)
			require.True(t, ok)
			(*ptr).Key = string(key)
			(*ptr).Value = db.FromString("60000000000")
			(*ptr).Type = repository.SettingTypeDuration
		}).Times(1)

		dur, errGet := i.GetDuration(t.Context(), testCategory, key)
		require.NoError(t, errGet)
		assert.Equal(t, time.Minute, dur)
	})

	t.Run("get default", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			ptr, ok := args.Get(2).(**repository.Setting)
			require.True(t, ok)
			(*ptr).Key = string(key)
			(*ptr).Type = repository.SettingTypeDuration
		}).Times(1)

		dur, errGet := i.GetDuration(t.Context(), testCategory, key)
		require.NoError(t, errGet)
		assert.Equal(t, time.Second, dur)
	})

	t.Run("get sensitive value", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(keySentitive),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			enc, errCrypt := i.Crypt(testhelpers.NewTestSpecs(true), "bleh2")
			require.NoError(t, errCrypt)
			ptr, ok := args.Get(2).(**repository.Setting)
			require.True(t, ok)
			(*ptr).Key = string(keySentitive)
			(*ptr).Type = repository.SettingTypeString
			(*ptr).Value = db.FromString(enc)
		}).Times(1)

		str, errGet := i.GetString(t.Context(), testCategory, keySentitive)
		require.NoError(t, errGet)
		assert.Equal(t, "bleh2", str)
	})

	t.Run("invalid type in database", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			ptr, ok := args.Get(2).(**repository.Setting)
			require.True(t, ok)
			(*ptr).Key = string(key)
			(*ptr).Value = db.FromString("60000000000")
			(*ptr).Type = repository.SettingTypeInt32
		}).Times(1)

		_, errGet := i.GetDuration(t.Context(), testCategory, key)
		require.Error(t, errGet)
		require.ErrorContains(t, errGet, "expected setting type duration")
	})

	t.Run("error from cache once", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(assert.AnError).Times(1)

		_, errGet := i.GetDuration(t.Context(), testCategory, key)
		require.ErrorIs(t, errGet, assert.AnError)
	})

	t.Run("use default is not found in db", func(t *testing.T) {
		mocks.read.ExpectQuery("-- name: SelectSetting").
			WithArgs("test." + string(key)).
			WillReturnError(db.ErrNoRows)

		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			fn, ok := args.Get(4).(cachestore.OnceFn)
			require.True(t, ok)
			v, errCall := fn(t.Context())
			require.NoError(t, errCall)
			require.NotNil(t, v)
			set, ok := v.(*repository.Setting)
			require.True(t, ok)
			assert.Empty(t, set.Key)
		}).Times(1)

		dur, errGet := i.GetDuration(t.Context(), testCategory, key)
		require.NoError(t, errGet)
		assert.Equal(t, time.Second, dur)
	})

	t.Run("returns db error", func(t *testing.T) {
		mocks.read.ExpectQuery("-- name: SelectSetting").
			WithArgs("test." + string(key)).
			WillReturnError(assert.AnError)

		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			fn, ok := args.Get(4).(cachestore.OnceFn)
			require.True(t, ok)
			v, errCall := fn(t.Context())
			require.ErrorIs(t, errCall, assert.AnError)
			require.NotNil(t, v)
			set, ok := v.(*repository.Setting)
			require.True(t, ok)
			assert.Empty(t, set.Key)
		}).Times(1)

		dur, errGet := i.GetDuration(t.Context(), testCategory, key)
		require.NoError(t, errGet)
		assert.Equal(t, time.Second, dur)
	})

	t.Run("no such setting", func(t *testing.T) {
		_, errGet := i.GetDuration(
			t.Context(),
			testCategory,
			settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", "")),
		)
		require.ErrorIs(t, errGet, settings.ErrUnknown)
	})

	t.Run("respects force refresh", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
			true,
		).Return(nil).Times(1)

		dur, errGet := i.GetDuration(t.Context(), testCategory, key, true)
		require.NoError(t, errGet)
		assert.Equal(t, time.Second, dur)

		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(key),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
			false,
		).Return(nil)

		dur, err = i.GetDuration(t.Context(), testCategory, key, false)
		require.NoError(t, err)
		assert.Equal(t, time.Second, dur)
	})

	t.Run("failed to decrypt sensitive value", func(t *testing.T) {
		s := &repository.Setting{}
		mocks.store.On(
			"Once",
			t.Context(),
			"settings:test."+string(keySentitive),
			&s,
			mock.AnythingOfType("time.Duration"),
			mock.Anything,
		).Return(nil).Run(func(args mock.Arguments) {
			ptr, ok := args.Get(2).(**repository.Setting)
			require.True(t, ok)
			(*ptr).Key = string(keySentitive)
			(*ptr).Type = repository.SettingTypeString
			(*ptr).Value = db.FromString("coucou")
		}).Times(1)

		_, err = i.GetString(t.Context(), testCategory, keySentitive)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to decrypt setting value")
	})
}

func Test_ParseValue(t *testing.T) {
	t.Run("known types", func(t *testing.T) {
		uuidV := types.NewIDV7Random()
		date := time.Date(1982, 4, 9, 15, 10, 10, 50, time.UTC)
		tests := []struct {
			value    any
			expected string
			typ      repository.SettingType
		}{
			{float32(1.23), "1.230000", repository.SettingTypeFloat32},
			{float64(-1.123456), "-1.123456", repository.SettingTypeFloat64},
			{int8(127), "127", repository.SettingTypeInt8},
			{int16(-5000), "-5000", repository.SettingTypeInt16},
			{int32(65536), "65536", repository.SettingTypeInt32},
			{int64(-123456789), "-123456789", repository.SettingTypeInt64},
			{uint8(127), "127", repository.SettingTypeUint8},
			{uint16(5000), "5000", repository.SettingTypeUint16},
			{uint32(65536), "65536", repository.SettingTypeUint32},
			{uint64(123456789), "123456789", repository.SettingTypeUint64},
			{uuidV, uuidV.String(), repository.SettingTypeUuid},
			{types.NullIDV7{}, "null", repository.SettingTypeNullUuid},
			{types.NullIDV7{Valid: true, IDV7: uuidV}, uuidV.String(), repository.SettingTypeNullUuid},
			{time.Second, "1000000000", repository.SettingTypeDuration},
			{date, "387213010000", repository.SettingTypeTime},
			{true, "true", repository.SettingTypeBool},
			{false, "false", repository.SettingTypeBool},
		}
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%T", tt.value), func(t *testing.T) {
				str, typ, _, err := settings.ParseValue(tt.value)
				require.NoError(t, err)
				assert.Equal(t, tt.expected, str)
				assert.Equal(t, tt.typ, typ)
			})
		}
	})

	t.Run("unhandled type", func(t *testing.T) {
		str, typ, _, err := settings.ParseValue(struct{ Hello string }{"world"})
		assert.Empty(t, str)
		assert.Empty(t, string(typ))
		require.Error(t, err)
		require.ErrorIs(t, err, settings.ErrUnhandledType)
	})
}

type sensitiveValue struct {
	t             testing.TB
	expectedValue string
	i             *settings.Instance
}

func (a sensitiveValue) Match(v any) bool {
	a.t.Helper()
	txt, ok := v.(pgtype.Text)
	assert.True(a.t, ok)
	assert.True(a.t, txt.Valid)
	decrypted, err := a.i.Decrypt(testhelpers.NewTestSpecs(true), txt.String)
	require.NoError(a.t, err)
	assert.Equal(a.t, a.expectedValue, decrypted)
	return true
}
