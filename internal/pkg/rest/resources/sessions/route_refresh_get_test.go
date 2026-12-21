package sessions_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleRefreshGet(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)

		input := sessions.RefreshGetInput{
			Session: *sess,
			User:    usr,
		}

		refreshedSess := testhelpers.GetTestSession(t)
		refreshedToken := "refreshed-jwt-token"

		m.auth.On("RefreshSession", t.Context(), mock.AnythingOfType("*repository.Session"), "").
			Return(refreshedSess, refreshedToken, nil).Once()

		resp, err := r.HandleRefreshGet(t.Context(), input)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)

		assert.Equal(t, refreshedSess.ID, out.Session.ID)
		assert.Equal(t, refreshedToken, out.Session.Token)
		assert.Equal(t, refreshedSess.Expiration, out.Session.Expire)

		assert.Equal(t, usr.ID(), out.User.ID)
		assert.Equal(t, usr.Email(), out.User.Email)
	})

	t.Run("renames the device with the app's header", func(t *testing.T) {
		r, m := getInstance(t)
		sess := testhelpers.GetTestSession(t)
		refreshed := testhelpers.GetTestSession(t)
		refreshed.DeviceName = db.FromString("Julien\u2019s MacBook Air")

		m.auth.On("RefreshSession", t.Context(), mock.AnythingOfType("*repository.Session"), "Julien\u2019s MacBook Air").
			Return(refreshed, "jwt", nil).
			Once()

		resp, err := r.HandleRefreshGet(t.Context(), sessions.RefreshGetInput{
			Session: *sess,
			User:    testhelpers.GetTestUser(t),
			Device:  "Julien%E2%80%99s MacBook Air",
		})
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		assert.Equal(t, new("Julien\u2019s MacBook Air"), out.Session.DeviceName)
	})

	t.Run("refresh error", func(t *testing.T) {
		r, m := getInstance(t)

		sess := testhelpers.GetTestSession(t)
		usr := testhelpers.GetTestUser(t)

		input := sessions.RefreshGetInput{
			Session: *sess,
			User:    usr,
		}

		m.auth.On("RefreshSession", t.Context(), mock.AnythingOfType("*repository.Session"), "").
			Return(nil, "", assert.AnError).Once()

		_, err := r.HandleRefreshGet(t.Context(), input)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update session")
	})
}
