package settings_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	module "busypeople.tech/server/internal/pkg/settings"
)

func Test_Resource_HandleGetCategories(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, _ := getInstance(t)

		resp, err := r.HandleGetCategories(t.Context(), settings.InputGetCategories{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(settings.CategoriesOutput)
		require.True(t, ok)
		assert.NotEmpty(t, out.List)
	})

	t.Run("includes registered category", func(t *testing.T) {
		err := module.RegisterCategory(
			module.CategoryRegisterParams{Key: "test_cat", Title: "Test Category", Description: "A test category"},
		)
		require.NoError(t, err)
		t.Cleanup(func() { module.UnregisterCategory("test_cat") })

		r, _ := getInstance(t)

		resp, err := r.HandleGetCategories(t.Context(), settings.InputGetCategories{})
		require.NoError(t, err)

		out, ok := resp.Response.(settings.CategoriesOutput)
		require.True(t, ok)

		var found *settings.CategoryOutput
		for _, c := range out.List {
			if c.Key == "test_cat" {
				found = &c
				break
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, "Test Category", found.Title)
		assert.Equal(t, "A test category", found.Description)
	})

	t.Run("exposes key title and description", func(t *testing.T) {
		err := module.RegisterCategory(
			module.CategoryRegisterParams{Key: "test_fields", Title: "Field Test", Description: "Check fields"},
		)
		require.NoError(t, err)
		t.Cleanup(func() { module.UnregisterCategory("test_fields") })

		r, _ := getInstance(t)

		resp, err := r.HandleGetCategories(t.Context(), settings.InputGetCategories{})
		require.NoError(t, err)

		out, ok := resp.Response.(settings.CategoriesOutput)
		require.True(t, ok)

		var found *settings.CategoryOutput
		for _, c := range out.List {
			if c.Key == "test_fields" {
				found = &c
				break
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, "test_fields", found.Key)
		assert.Equal(t, "Field Test", found.Title)
		assert.Equal(t, "Check fields", found.Description)
	})
}
