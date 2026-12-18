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

func Test_Instance_GetV4(t *testing.T) {
	def := types.NewIDV7Random()
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     def,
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
		(*ptr).Value = db.FromString("c1bbdd16-f31c-706e-baa6-af70469a5d1d")
		(*ptr).Type = repository.SettingTypeUuid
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

	// Thirs call returns an invalid v4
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
		(*ptr).Value = db.FromString("197fdd5-fb3c-75ec-830c-175c10b0818c")
		(*ptr).Type = repository.SettingTypeUuid
	}).Times(1)

	v, err := i.GetIDV7(t.Context(), testCategory, key)
	require.NoError(t, err)
	vv, err := types.NewIDV7("c1bbdd16-f31c-706e-baa6-af70469a5d1d")
	require.NoError(t, err)
	assert.Equal(t, vv, v)

	v, err = i.GetIDV7(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.True(t, v.Zero())

	v, err = i.GetIDV7(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid UUID")
	assert.True(t, v.Zero())
}

func Test_Instance_GetNullV7(t *testing.T) {
	def := types.NullIDV7{}
	i, mocks := getInstance(t)
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	err := settings.Register(
		settings.RegisterParams{
			Key:         key,
			Category:    testCategory,
			Title:       "a title",
			Default:     def,
			Description: "toto",
		},
	)
	require.NoError(t, err)

	s := &repository.Setting{}

	// First call returns a value with a valid UUID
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
		(*ptr).Value = db.FromString("c1bbdd16-f31c-706e-baa6-af70469a5d1d")
		(*ptr).Type = repository.SettingTypeNullUuid
	}).Times(1)

	// Second call returns a value with a invalid UUID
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
		(*ptr).Value = db.FromString("null")
		(*ptr).Type = repository.SettingTypeNullUuid
	}).Times(1)

	// Third call returns an error
	mocks.store.On(
		"Once",
		t.Context(),
		"settings:test."+string(key),
		&s,
		mock.AnythingOfType("time.Duration"),
		mock.Anything,
	).Return(assert.AnError).Times(1)

	// Fourth call returns an invalid v4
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
		(*ptr).Value = db.FromString("197fdd5-fb3c-75ec-830c-175c10b0818c")
		(*ptr).Type = repository.SettingTypeNullUuid
	}).Times(1)

	v, err := i.GetNullIDV7(t.Context(), testCategory, key)
	require.NoError(t, err)
	exp, err := types.NewIDV7("c1bbdd16-f31c-706e-baa6-af70469a5d1d")
	require.NoError(t, err)
	assert.Equal(t, types.NullIDV7{Valid: true, IDV7: exp}, v)

	v, err = i.GetNullIDV7(t.Context(), testCategory, key)
	require.NoError(t, err)
	assert.Equal(t, types.NullIDV7{}, v)

	v, err = i.GetNullIDV7(t.Context(), testCategory, key)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, types.NullIDV7{}, v)

	v, err = i.GetNullIDV7(t.Context(), testCategory, key)
	require.ErrorContains(t, err, "invalid UUID")
	assert.Equal(t, types.NullIDV7{}, v)
}
