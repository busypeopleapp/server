package sessions_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleDelete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)

		input := sessions.DeleteInput{
			Session: *sess,
			User:    usr,
		}

		m.auth.On("DeleteSession", t.Context(), sess.ID).
			Return(nil).Once()

		headers, err := r.HandleDelete(t.Context(), input)
		require.NoError(t, err)
		assert.Nil(t, headers)
	})

	t.Run("no session", func(t *testing.T) {
		r, _ := getInstance(t)

		input := sessions.DeleteInput{}

		headers, err := r.HandleDelete(t.Context(), input)
		require.NoError(t, err)
		assert.Nil(t, headers)
	})

	t.Run("delete error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)

		input := sessions.DeleteInput{
			Session: *sess,
			User:    usr,
		}

		m.auth.On("DeleteSession", t.Context(), sess.ID).
			Return(assert.AnError).Once()

		_, err := r.HandleDelete(t.Context(), input)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to delete session")
	})
}
