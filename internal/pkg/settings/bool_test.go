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

func Test_Instance_GetBool(t *testing.T) {
	i, mocks := getInstance(t)

	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     false,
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
		(*ptr).Value = db.FromString("true")
		(*ptr).Type = repository.SettingTypeBool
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
		(*ptr).Type = repository.SettingTypeBool
	}).Times(1)

	v, err := i.GetBool(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.True(t, v)

	v, err = i.GetBool(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.False(t, v)

	v, err = i.GetBool(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid syntax")
	assert.False(t, v)
}
