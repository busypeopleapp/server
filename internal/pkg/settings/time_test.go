package settings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_GetTime(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     time.Now(),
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
		(*ptr).Value = db.FromString("387213010000")
		(*ptr).Type = repository.SettingTypeTime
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
		(*ptr).Value = db.FromString("hello")
		(*ptr).Type = repository.SettingTypeTime
	}).Times(1)

	v, err := i.GetTime(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, int64(387213010000000000), v.UnixNano())

	v, err = i.GetTime(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.True(t, v.IsZero(), "Expected zero value for time.Time on error")

	v, err = i.GetTime(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid syntax")
	assert.True(t, v.IsZero(), "Expected zero value for time.Time on error")
}

func Test_Instance_GetDuration(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     time.Second,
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
		(*ptr).Value = db.FromString("100000000000")
		(*ptr).Type = repository.SettingTypeDuration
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
		(*ptr).Value = db.FromString("hello")
		(*ptr).Type = repository.SettingTypeDuration
	}).Times(1)

	// Fourth call returns a negative value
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
		(*ptr).Value = db.FromString("-1000")
		(*ptr).Type = repository.SettingTypeDuration
	}).Times(1)

	v, err := i.GetDuration(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, time.Minute+(40*time.Second), v)

	v, err = i.GetDuration(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, time.Duration(0), v)

	v, err = i.GetDuration(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid syntax")
	assert.Equal(t, time.Duration(0), v)

	v, err = i.GetDuration(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "negative duration")
	assert.Equal(t, time.Duration(0), v)
}
