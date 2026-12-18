package users_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchMe(t *testing.T) {
	me := func(t *testing.T) auth.AuthenticatedUser {
		t.Helper()
		var in auth.AuthenticatedUser
		in.User = testhelpers.GetTestUser(t)
		return in
	}

	t.Run("a user sets their own time zone", func(t *testing.T) {
		r, m := getInstance(t)
		in := me(t)
		id := in.User.ID()
		tz := types.Patch[string]{Set: true, Value: new("Europe/Paris")}
		m.users.On("Update", mock.Anything, m.auth, id, usersPkg.UpdateParams{TimeZone: tz, Admin: &id}, mock.Anything).
			Return(in.User, nil).Once()
		resp, err := r.HandlePatchMe(t.Context(), users.PatchMeInput{AuthenticatedUser: in, TimeZone: tz})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("a user sets their own language, nothing else", func(t *testing.T) {
		r, m := getInstance(t)
		in := me(t)
		id := in.User.ID()
		fr := repository.LocaleFrFR
		m.users.On("Update", mock.Anything, m.auth, id, usersPkg.UpdateParams{Locale: &fr, Admin: &id}, mock.Anything).
			Return(in.User, nil).Once()
		_, err := r.HandlePatchMe(t.Context(), users.PatchMeInput{AuthenticatedUser: in, Locale: &fr})
		require.NoError(t, err)

		m.users.On("Update", mock.Anything, m.auth, id, mock.Anything, mock.Anything).
			Return(nil, usersPkg.ErrInvalidLocale).Once()
		_, err = r.HandlePatchMe(
			t.Context(),
			users.PatchMeInput{AuthenticatedUser: in, Locale: new(repository.Locale("xx"))},
		)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "locale")
	})

	t.Run("an unknown time zone is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		in := me(t)
		m.users.On("Update", mock.Anything, m.auth, in.User.ID(), mock.Anything, mock.Anything).
			Return(nil, usersPkg.ErrInvalidTimeZone).Once()
		_, err := r.HandlePatchMe(t.Context(), users.PatchMeInput{
			AuthenticatedUser: in, TimeZone: types.Patch[string]{Set: true, Value: new("Mars/Olympus")},
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "time_zone")
	})
}
