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

func Test_Instance_GetGetString(t *testing.T) {
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     "hello",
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
		(*ptr).Value = db.FromString("world")
		(*ptr).Type = repository.SettingTypeString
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

	v, err := i.GetString(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, "world", v)

	v, err = i.GetString(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, v)
}
