package validations_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/validations"
)

func Test_Resource_HandlePasswordPost(t *testing.T) {
	t.Run("valid password", func(t *testing.T) {
		r, m := getInstance(t)

		m.auth.On("PasswordScore", mock.Anything, "V3ryStr0ng!P@ss").
			Return(float32(0.85), nil).Once()

		resp, err := r.HandlePasswordPost(t.Context(), validations.PasswordPostInput{
			Password: "V3ryStr0ng!P@ss",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(validations.ScoreOutput)
		require.True(t, ok)
		assert.True(t, out.Valid)
		assert.InDelta(t, float32(0.85), out.Score, 0.001)
		assert.Empty(t, out.Messages)
	})

	t.Run("password empty", func(t *testing.T) {
		r, m := getInstance(t)

		m.auth.On("PasswordScore", mock.Anything, "").
			Return(float32(0), auth.ErrPasswordEmpty).Once()

		resp, err := r.HandlePasswordPost(t.Context(), validations.PasswordPostInput{
			Password: "",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(validations.ScoreOutput)
		require.True(t, ok)
		assert.False(t, out.Valid)
		assert.InDelta(t, float32(0), out.Score, 0.001)
		assert.NotEmpty(t, out.Messages)
	})

	t.Run("password too common", func(t *testing.T) {
		r, m := getInstance(t)

		m.auth.On("PasswordScore", mock.Anything, "password123").
			Return(float32(0), auth.ErrPasswordTooCommon).Once()

		resp, err := r.HandlePasswordPost(t.Context(), validations.PasswordPostInput{
			Password: "password123",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(validations.ScoreOutput)
		require.True(t, ok)
		assert.False(t, out.Valid)
		assert.InDelta(t, float32(0), out.Score, 0.001)
	})

	t.Run("password too short", func(t *testing.T) {
		r, m := getInstance(t)

		m.auth.On("PasswordScore", mock.Anything, "ab").
			Return(float32(0), auth.ErrPasswordTooShort).Once()

		resp, err := r.HandlePasswordPost(t.Context(), validations.PasswordPostInput{
			Password: "ab",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(validations.ScoreOutput)
		require.True(t, ok)
		assert.False(t, out.Valid)
	})

	t.Run("password too simple", func(t *testing.T) {
		r, m := getInstance(t)

		m.auth.On("PasswordScore", mock.Anything, "aaaaaaaaaaaa").
			Return(float32(0), auth.ErrPasswordTooSimple).Once()

		resp, err := r.HandlePasswordPost(t.Context(), validations.PasswordPostInput{
			Password: "aaaaaaaaaaaa",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(validations.ScoreOutput)
		require.True(t, ok)
		assert.False(t, out.Valid)
	})

	t.Run("unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		m.auth.On("PasswordScore", mock.Anything, "test").
			Return(float32(0), errors.New("settings error")).Once()

		_, err := r.HandlePasswordPost(t.Context(), validations.PasswordPostInput{
			Password: "test",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "settings error")
	})
}
