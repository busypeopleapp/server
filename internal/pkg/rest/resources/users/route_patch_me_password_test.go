package users_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func Test_Resource_HandlePatchMePassword(t *testing.T) {
	// passwordInput is a change by a user with a password.
	passwordInput := func(t *testing.T, signOut bool) (users.PatchMePasswordInput, *usersMocks.User) {
		t.Helper()
		usr := usersMocks.NewUser(t)
		usr.On("HasPassword").Return(true).Maybe()
		usr.On("ID").Return(types.NewIDV7Random()).Maybe()
		in := users.PatchMePasswordInput{
			Session:              *testhelpers.GetTestSession(t),
			User:                 usr,
			CurrentPassword:      "Old-password-1",
			Password:             "New-password-2",
			SignOutOtherSessions: signOut,
		}
		return in, usr
	}
	inTX := mock.MatchedBy(func(tx pgx.Tx) bool { return tx != nil })

	t.Run("changes it and signs the other sessions out", func(t *testing.T) {
		r, m := getInstance(t)
		in, usr := passwordInput(t, true)
		ended := []types.IDV7{types.NewIDV7Random()}

		m.auth.On("CheckPassword", usr, "Old-password-1").Return(true, nil).Once()
		m.write.ExpectBegin()
		usr.On("SetPassword", mock.Anything, m.auth, "New-password-2", inTX).Return(nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, usr.ID(), inTX).Return(nil).Once()
		m.auth.On("EndOtherSessions", mock.Anything, usr.ID(), types.NewNullIDV7FromIDV7(&in.Session.ID),
			auth.EndReasonPasswordChanged, inTX).Return(ended, nil).Once()
		m.write.ExpectCommit()
		usr.On("ForgetCache", mock.Anything).Return().Once()
		m.auth.On("ForgetSessions", mock.Anything, ended).Return().Once()

		_, err := r.HandlePatchMePassword(t.Context(), in)
		require.NoError(t, err)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("unticked, the other sessions stay", func(t *testing.T) {
		r, m := getInstance(t)
		in, usr := passwordInput(t, false)

		m.auth.On("CheckPassword", usr, "Old-password-1").Return(true, nil).Once()
		m.write.ExpectBegin()
		usr.On("SetPassword", mock.Anything, m.auth, "New-password-2", inTX).Return(nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, usr.ID(), inTX).Return(nil).Once()
		m.write.ExpectCommit()
		usr.On("ForgetCache", mock.Anything).Return().Once()

		_, err := r.HandlePatchMePassword(t.Context(), in)
		require.NoError(t, err)
		m.auth.AssertNotCalled(t, "EndOtherSessions")
	})

	t.Run("a wrong current password is a field error", func(t *testing.T) {
		r, m := getInstance(t)
		in, usr := passwordInput(t, true)
		m.auth.On("CheckPassword", usr, "Old-password-1").Return(false, nil).Once()

		_, err := r.HandlePatchMePassword(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["current_password"])
	})

	t.Run("a refused password is a field error, and nothing changes", func(t *testing.T) {
		r, m := getInstance(t)
		in, usr := passwordInput(t, true)

		m.auth.On("CheckPassword", usr, "Old-password-1").Return(true, nil).Once()
		m.write.ExpectBegin()
		usr.On("SetPassword", mock.Anything, m.auth, "New-password-2", inTX).Return(auth.ErrPasswordTooSimple).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePatchMePassword(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("ending the sessions fails: everything rolls back", func(t *testing.T) {
		r, m := getInstance(t)
		in, usr := passwordInput(t, true)

		m.auth.On("CheckPassword", usr, "Old-password-1").Return(true, nil).Once()
		m.write.ExpectBegin()
		usr.On("SetPassword", mock.Anything, m.auth, "New-password-2", inTX).Return(nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, usr.ID(), inTX).Return(nil).Once()
		m.auth.On("EndOtherSessions", mock.Anything, usr.ID(), mock.Anything, auth.EndReasonPasswordChanged, inTX).
			Return(nil, assert.AnError).Once()
		m.write.ExpectRollback()

		_, err := r.HandlePatchMePassword(t.Context(), in)
		require.ErrorIs(t, err, assert.AnError)
		require.NoError(t, m.write.ExpectationsWereMet())
		usr.AssertNotCalled(t, "ForgetCache", mock.Anything)
	})

	// firstInput is a first password, on an account without one.
	firstInput := func(t *testing.T, signedInAt time.Time) (users.PatchMePasswordInput, *usersMocks.User) {
		t.Helper()
		usr := usersMocks.NewUser(t)
		usr.On("HasPassword").Return(false).Maybe()
		usr.On("ID").Return(types.NewIDV7Random()).Maybe()
		sess := *testhelpers.GetTestSession(t)
		sess.AuthenticatedAt = signedInAt
		return users.PatchMePasswordInput{Session: sess, User: usr, Password: "New-password-2"}, usr
	}

	t.Run("a first password, after a recent sign-in, is mailed", func(t *testing.T) {
		r, m := getInstance(t)
		in, usr := firstInput(t, time.Now())

		m.write.ExpectBegin()
		usr.On("SetPassword", mock.Anything, m.auth, "New-password-2", inTX).Return(nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, usr.ID(), inTX).Return(nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Template == "password_added" && msg.Recipient == usr.ID() &&
				msg.Workspace == in.Session.Workspace
		}), inTX).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		usr.On("ForgetCache", mock.Anything).Return().Once()

		_, err := r.HandlePatchMePassword(t.Context(), in)
		require.NoError(t, err)
		m.auth.AssertNotCalled(t, "CheckPassword", mock.Anything, mock.Anything)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("a first password needs a recent sign-in", func(t *testing.T) {
		r, _ := getInstance(t)
		in, _ := firstInput(t, time.Now().Add(-time.Hour))

		_, err := r.HandlePatchMePassword(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.RecentAuthRequired, restErr.Type)
	})

	t.Run("a password to change needs the current one", func(t *testing.T) {
		r, m := getInstance(t)
		in, _ := passwordInput(t, true)
		in.CurrentPassword = ""

		_, err := r.HandlePatchMePassword(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["current_password"])
		m.auth.AssertNotCalled(t, "CheckPassword", mock.Anything, mock.Anything)
	})
}
