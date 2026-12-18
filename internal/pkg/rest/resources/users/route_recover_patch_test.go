package users_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func newMockUserWithSetPassword(t *testing.T, password string, err error) *usersMocks.User {
	t.Helper()

	usr := usersMocks.NewUser(t)
	// In the token's transaction.
	usr.On("SetPassword", mock.Anything, mock.Anything, password, mock.MatchedBy(func(tx pgx.Tx) bool {
		return tx != nil
	})).Return(err).Once()
	usr.On("ID").Return(types.NewIDV7Random()).Maybe()
	// Once committed.
	usr.On("ForgetCache", mock.Anything).Return().Maybe()

	return usr
}

func expectMockUserForMailing(usr *usersMocks.User) {
	usr.On("ID").Return(types.NewIDV7Random()).Maybe()
	usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
	usr.On("GetNames", mock.Anything, mock.Anything).Return(usersPkg.Names{}, nil).Maybe()
}

func Test_Resource_HandleRecoverPatch(t *testing.T) {
	t.Run("signs every session out when asked, and says so in the mail", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "newPassword1!", nil)
		uid := types.NewIDV7Random()
		usr.On("ID").Unset()
		usr.On("ID").Return(uid)
		usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
		usr.On("GetNames", mock.Anything, mock.Anything).Return(usersPkg.Names{}, nil).Maybe()
		ended := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, uid, mock.Anything).Return(nil).Once()
		// No session of its own: none is kept.
		m.auth.On("EndOtherSessions", mock.Anything, uid, types.NullIDV7{}, auth.EndReasonPasswordReset, mock.Anything).
			Return(ended, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			// Signed out: no link to review the sessions.
			return msg.Template == "account_recovered" && msg.Data.Secondary == nil && len(msg.Data.Lines) == 1
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		m.auth.On("ForgetSessions", mock.Anything, ended).Return().Once()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!", Token: "valid-token", SignOutOtherSessions: true,
		})
		require.NoError(t, err)
	})

	t.Run("happy path mailing disabled", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "newPassword1!", nil)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.write.ExpectCommit()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "valid-token",
		})
		require.NoError(t, err)
		usr.AssertCalled(t, "ForgetCache", mock.Anything)
	})

	t.Run("happy path mailing enabled without workspace", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "newPassword1!", nil)
		expectMockUserForMailing(usr)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		completed := testhelpers.WatchMetric(t, "bp_users_accounts_recoveries_total", "step", "completed")
		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "valid-token",
		})
		require.NoError(t, err)
		completed(1)
	})

	t.Run("happy path mailing enabled with workspace", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		usr := newMockUserWithSetPassword(t, "newPassword1!", nil)
		expectMockUserForMailing(usr)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		in := users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "valid-token",

			Workspace: ws}

		_, err := r.HandleRecoverPatch(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("send mail error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "newPassword1!", nil)
		expectMockUserForMailing(usr)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), errors.New("mail error")).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "valid-token",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to send mail")
	})

	t.Run("trusted browsers that cannot be forgotten fail the recovery", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "newPassword1!", nil)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.mfa.On("ForgetBrowsers", mock.Anything, mock.Anything, mock.Anything).Return(errors.New("boom")).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "valid-token",
		})
		require.Error(t, err)
	})

	t.Run("expired token", func(t *testing.T) {
		r, m := getInstance(t)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "expired-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(nil, auth.ErrExpiredOneTimeToken).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "expired-token",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.ExpiredOTT, restErr.Type)
	})

	t.Run("invalid token", func(t *testing.T) {
		r, m := getInstance(t)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "bad-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(nil, auth.ErrInvalidOneTimeToken).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "bad-token",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})

	t.Run("token parse error", func(t *testing.T) {
		r, m := getInstance(t)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(nil, errors.New("unexpected error")).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "token",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "unexpected error")
	})

	t.Run("password empty", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "", auth.ErrPasswordEmpty)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "",
			Token:    "valid-token",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
	})

	t.Run("password too common", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "password123", auth.ErrPasswordTooCommon)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "password123",
			Token:    "valid-token",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
	})

	t.Run("password too short", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "ab", auth.ErrPasswordTooShort)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "ab",
			Token:    "valid-token",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
	})

	t.Run("password too simple", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "aaaaaaaaaaaa", auth.ErrPasswordTooSimple)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "aaaaaaaaaaaa",
			Token:    "valid-token",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
	})

	t.Run("set password unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := newMockUserWithSetPassword(t, "newPassword1!", errors.New("unexpected db error"))

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, "valid-token", mails.RecoverOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPatch(t.Context(), users.RecoverPatchInput{
			Password: "newPassword1!",
			Token:    "valid-token",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "unexpected db error")
	})
}
