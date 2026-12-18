package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_BuildLink(t *testing.T) {
	t.Run("with workspace", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID)
		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, nil).
			Once()

		nullID := types.NewNullIDV7FromIDV7(&wsID)
		link, err := i.BuildLink(t.Context(), nullID, "/dashboard")
		require.NoError(t, err)
		assert.Equal(t, "https://test-slug.example.com/dashboard", link)
	})

	t.Run("without workspace, on the admin host", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, nil).
			Once()

		link, err := i.BuildLink(t.Context(), types.NullIDV7{}, "/login")
		require.NoError(t, err)
		assert.Equal(t, "https://admin.example.com/login", link)
	})

	t.Run("insecure mode", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(true, nil).
			Once()

		link, err := i.BuildLink(t.Context(), types.NullIDV7{}, "/page")
		require.NoError(t, err)
		assert.Equal(t, "http://admin.example.com/page", link)
	})

	t.Run("relative link without leading slash", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, nil).
			Once()

		link, err := i.BuildLink(t.Context(), types.NullIDV7{}, "page")
		require.NoError(t, err)
		assert.Equal(t, "https://admin.example.com/page", link)
	})

	t.Run("empty relative link", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, nil).
			Once()

		link, err := i.BuildLink(t.Context(), types.NullIDV7{}, "")
		require.NoError(t, err)
		assert.Equal(t, "https://admin.example.com/", link)
	})

	t.Run("workspace not found", func(t *testing.T) {
		i, mk := getInstance(t)
		wsID := types.NewIDV7Random()

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, wsID, true)

		nullID := types.NewNullIDV7FromIDV7(&wsID)
		link, err := i.BuildLink(t.Context(), nullID, "/x")
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get workspace")
		assert.Empty(t, link)
	})

	t.Run("failed to get domain", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("", assert.AnError).
			Once()

		link, err := i.BuildLink(t.Context(), types.NullIDV7{}, "/x")
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get app domain setting")
		assert.Empty(t, link)
	})

	t.Run("failed to get insecure mode", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, assert.AnError).
			Once()

		link, err := i.BuildLink(t.Context(), types.NullIDV7{}, "/x")
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get insecure mode setting")
		assert.Empty(t, link)
	})
}

func Test_Instance_AdminURL(t *testing.T) {
	t.Run("admin host without trailing slash", func(t *testing.T) {
		i, mk := getInstance(t)

		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, nil).
			Once()

		u, err := i.AdminURL(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "https://admin.example.com", u)
	})
}

func Test_Workspace_BuildLink(t *testing.T) {
	t.Run("delegates to instance BuildLink", func(t *testing.T) {
		ws, mk := getWorkspace(t)

		testhelpers.ExpectCacheGetWorkspace(t, mk.store, mk.read, ws.ID())
		mk.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
			Return("example.com", nil).
			Once()
		mk.settings.On("GetBool", mock.Anything, settings.CommonCategory, settings.CommonInsecureMode).
			Return(false, nil).
			Once()

		link, err := ws.BuildLink(t.Context(), "/settings")
		require.NoError(t, err)
		assert.Equal(t, "https://test-slug.example.com/settings", link)
	})
}
