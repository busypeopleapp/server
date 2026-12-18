package settings_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_GetUint8(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     uint8(42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("43")
		(*ptr).Type = repository.SettingTypeUint8
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	// Third call returns an invalid value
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
		(*ptr).Value = db.FromString("foobar")
		(*ptr).Type = repository.SettingTypeUint8
	}).Times(1)

	v, err := i.GetUint8(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, uint8(43), v)

	v, err = i.GetUint8(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, uint8(0), v)

	v, err = i.GetUint8(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid syntax")
	assert.Equal(t, uint8(0), v)
}

func Test_Instance_GetUint16(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     uint16(42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("43")
		(*ptr).Type = repository.SettingTypeUint16
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetUint16(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, uint16(43), v)
	v, err = i.GetUint16(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, uint16(0), v)
}

func Test_Instance_GetUint32(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     uint32(42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("43")
		(*ptr).Type = repository.SettingTypeUint32
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetUint32(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, uint32(43), v)
	v, err = i.GetUint32(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, uint32(0), v)
}

func Test_Instance_GetUint64(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     uint64(42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("43")
		(*ptr).Type = repository.SettingTypeUint64
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetUint64(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, uint64(43), v)
	v, err = i.GetUint64(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, uint64(0), v)
}

func Test_Instance_GetInt8(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     int8(-42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("-43")
		(*ptr).Type = repository.SettingTypeInt8
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	// Third call returns an invalid value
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
		(*ptr).Value = db.FromString("456456456456456456456")
		(*ptr).Type = repository.SettingTypeInt8
	}).Times(1)

	v, err := i.GetInt8(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, int8(-43), v)

	v, err = i.GetInt8(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, int8(0), v)

	v, err = i.GetInt8(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "value out of range")
	assert.Equal(t, int8(0), v)
}

func Test_Instance_GetInt16(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     int16(-42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("-43")
		(*ptr).Type = repository.SettingTypeInt16
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetInt16(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, int16(-43), v)
	v, err = i.GetInt16(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, int16(0), v)
}

func Test_Instance_GetInt32(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     int32(-42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("-43")
		(*ptr).Type = repository.SettingTypeInt32
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetInt32(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, int32(-43), v)
	v, err = i.GetInt32(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, int32(0), v)
}

func Test_Instance_GetInt64(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     int64(-42),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("-43")
		(*ptr).Type = repository.SettingTypeInt64
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetInt64(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, int64(-43), v)
	v, err = i.GetInt64(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, int64(0), v)
}

func Test_Instance_GetFloat32(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     float32(-42.5),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("-43.5")
		(*ptr).Type = repository.SettingTypeFloat32
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	// Third call returns an invalid value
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
		(*ptr).Value = db.FromString("5,3")
		(*ptr).Type = repository.SettingTypeFloat32
	}).Times(1)

	v, err := i.GetFloat32(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.InEpsilon(t, float32(-43.5), v, 0.1)

	v, err = i.GetFloat32(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, v)

	v, err = i.GetFloat32(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid syntax")
	assert.Zero(t, v)
}

func Test_Instance_GetFloat64(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     float64(-42.5),
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value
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
		(*ptr).Value = db.FromString("-43.5")
		(*ptr).Type = repository.SettingTypeFloat64
	}).Times(1)

	// Second call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	v, err := i.GetFloat64(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.InEpsilon(t, float64(-43.5), v, 0.1)
	v, err = i.GetFloat64(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, v)
}
