package settings_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGet(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		list := map[module.Key][]*module.Setting{
			"app": {
				testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
					testhelpers.WithDescription("Application domain"),
					testhelpers.WithValue("example.com"),
					testhelpers.WithDefault("busypeople.app"),
				),
				testhelpers.NewTestSetting("app.debug", repository.SettingTypeBool,
					testhelpers.WithValue("false"),
					testhelpers.WithDefault("false"),
				),
			},
		}

		in := settings.InputGet{}
		counts := map[module.Key]int64{"app": 2}
		m.settings.On("Search", t.Context(), mock.Anything, mock.Anything, "", false, in.Offset(), in.Limit()).
			Return(list, int64(2), counts, nil).Once()

		resp, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingsOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
		require.Len(t, out.CountByCategory, 1)
		assert.Equal(t, "app", out.CountByCategory[0].Key)
		assert.Equal(t, uint64(2), out.CountByCategory[0].Count)
	})

	t.Run("empty results", func(t *testing.T) {
		r, m := getInstance(t)

		in := settings.InputGet{}
		m.settings.On("Search", t.Context(), mock.Anything, mock.Anything, "", false, in.Offset(), in.Limit()).
			Return(map[module.Key][]*module.Setting{}, int64(0), map[module.Key]int64{}, nil).Once()

		resp, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingsOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("with search filter", func(t *testing.T) {
		r, m := getInstance(t)

		list := map[module.Key][]*module.Setting{
			"app": {
				testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
					testhelpers.WithValue("example.com"),
					testhelpers.WithDefault("busypeople.app"),
				),
			},
		}

		in := settings.InputGet{Search: "domain"}
		counts := map[module.Key]int64{"app": 1}
		m.settings.On("Search", t.Context(), mock.Anything, mock.Anything, "domain", false, in.Offset(), in.Limit()).
			Return(list, int64(1), counts, nil).Once()

		resp, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)

		out, ok := resp.Response.(settings.SettingsOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("with categories filter", func(t *testing.T) {
		r, m := getInstance(t)

		list := map[module.Key][]*module.Setting{
			"app": {
				testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
					testhelpers.WithValue("example.com"),
					testhelpers.WithDefault("busypeople.app"),
				),
			},
		}

		in := settings.InputGet{Categories: []string{"app"}}
		counts := map[module.Key]int64{"app": 1}
		m.settings.On("Search", t.Context(), mock.Anything,
			[]module.Key{"app"}, "", false, in.Offset(), in.Limit(),
		).Return(list, int64(1), counts, nil).Once()

		resp, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)

		out, ok := resp.Response.(settings.SettingsOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("with only modified filter", func(t *testing.T) {
		r, m := getInstance(t)

		in := settings.InputGet{OnlyModified: true}
		m.settings.On("Search", t.Context(), mock.Anything, mock.Anything, "", true, in.Offset(), in.Limit()).
			Return(map[module.Key][]*module.Setting{}, int64(0), map[module.Key]int64{}, nil).Once()

		resp, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("search error", func(t *testing.T) {
		r, m := getInstance(t)

		in := settings.InputGet{}
		m.settings.On("Search", t.Context(), mock.Anything, mock.Anything, "", false, in.Offset(), in.Limit()).
			Return(nil, int64(0), map[module.Key]int64{}, assert.AnError).Once()

		_, err := r.HandleGet(t.Context(), in)
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("valid pagination", func(t *testing.T) {
		r, m := getInstance(t)

		list := map[module.Key][]*module.Setting{
			"app": {
				testhelpers.NewTestSetting("app.domain", repository.SettingTypeString,
					testhelpers.WithValue("example.com"),
					testhelpers.WithDefault("busypeople.app"),
				),
			},
		}

		in := settings.InputGet{
			PaginationInput: testhelpers.GetTestPaginationInput(t, 0, 1),
		}

		req := httptest.NewRequest(http.MethodGet, "/settings", nil)
		ctx := route.WithRequest(t.Context(), req)

		counts := map[module.Key]int64{"app": 5}
		m.settings.On("Search", ctx, mock.Anything, mock.Anything, "", false, int32(0), int32(1)).
			Return(list, int64(5), counts, nil).Once()

		resp, err := r.HandleGet(ctx, in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)

		out, ok := resp.Response.(settings.SettingsOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("pagination error", func(t *testing.T) {
		r, m := getInstance(t)

		in := settings.InputGet{
			PaginationInput: testhelpers.GetTestPaginationInput(t, 100, 10),
		}

		m.settings.On("Search", t.Context(), mock.Anything, mock.Anything, "", false, int32(100), int32(10)).
			Return(map[module.Key][]*module.Setting{}, int64(5), map[module.Key]int64{}, nil).Once()

		_, err := r.HandleGet(t.Context(), in)
		require.Error(t, err)
	})
}
