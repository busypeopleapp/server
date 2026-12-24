package users_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleRecoverPost(t *testing.T) {
	t.Run("mailing disabled", func(t *testing.T) {
		r, m := getInstance(t)

		m.mailing.On("Enabled", mock.Anything).Return(false).Once()

		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "test@example.com",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NoMailing, restErr.Type)
	})

	t.Run("user not found", func(t *testing.T) {
		r, m := getInstance(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "unknown@example.com", mock.Anything).
			Return(nil, usersPkg.ErrNoSuchUser).Once()
		m.write.ExpectRollback()

		ignored := testhelpers.WatchMetric(t, "bp_users_accounts_recoveries_total", "step", "ignored")
		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "unknown@example.com",
		})
		require.NoError(t, err)
		ignored(1)
	})

	t.Run("get user database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "test@example.com", mock.Anything).
			Return(nil, errors.New("db error")).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "test@example.com",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to search user")
	})

	t.Run("no workspace and not instance admin", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		m.write.ExpectRollback()

		ignored := testhelpers.WatchMetric(t, "bp_users_accounts_recoveries_total", "step", "ignored")
		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "foo@bar.com",
		})
		require.NoError(t, err)
		ignored(1)
	})

	t.Run("with workspace but not member", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		ws.On("IsMember", mock.Anything, usr.ID(), mock.Anything).
			Return(false, nil).Once()
		m.write.ExpectRollback()

		in := users.RecoverPostInput{
			Email: "foo@bar.com",

			Workspace: ws}

		ignored := testhelpers.WatchMetric(t, "bp_users_accounts_recoveries_total", "step", "ignored")
		_, err := r.HandleRecoverPost(t.Context(), in)
		require.NoError(t, err)
		ignored(1)
	})

	t.Run("with workspace membership check error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		ws.On("IsMember", mock.Anything, usr.ID(), mock.Anything).
			Return(false, errors.New("db error")).Once()
		m.write.ExpectRollback()

		in := users.RecoverPostInput{
			Email: "foo@bar.com",

			Workspace: ws}

		_, err := r.HandleRecoverPost(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to check user ws membership")
	})

	t.Run("happy path instance admin without workspace", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestAdminUser(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		m.auth.On("GetOneTimeToken", mock.Anything, usr.ID(), mails.RecoverOTTUsage, mock.Anything).
			Return("test-token", time.Now().Add(time.Hour), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		requested := testhelpers.WatchMetric(t, "bp_users_accounts_recoveries_total", "step", "requested")
		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "foo@bar.com",
		})
		require.NoError(t, err)
		requested(1)
	})

	t.Run("happy path with workspace member", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		ws.On("IsMember", mock.Anything, usr.ID(), mock.Anything).
			Return(true, nil).Once()
		paris, err := time.LoadLocation("Europe/Paris")
		require.NoError(t, err)
		m.workHours.On("Location", mock.Anything, ws.ID(), usr.TimeZone()).Return(paris, nil).Once()
		m.auth.On("GetOneTimeToken", mock.Anything, usr.ID(), mails.RecoverOTTUsage, mock.Anything).
			Return("test-token", time.Date(2026, time.July, 1, 19, 19, 21, 0, time.UTC), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return strings.HasSuffix(msg.Data.Facts[1].Value, " 21:19:21 (Europe/Paris)")
		}), mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		in := users.RecoverPostInput{
			Email: "foo@bar.com",

			Workspace: ws}

		_, err = r.HandleRecoverPost(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("generate mail error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestAdminUser(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		m.auth.On("GetOneTimeToken", mock.Anything, usr.ID(), mails.RecoverOTTUsage, mock.Anything).
			Return("", time.Time{}, errors.New("token error")).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "foo@bar.com",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to generate mail")
	})

	t.Run("send mail error", func(t *testing.T) {
		r, m := getInstance(t)

		usr := testhelpers.GetTestAdminUser(t)

		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com", mock.Anything).
			Return(usr, nil).Once()
		m.auth.On("GetOneTimeToken", mock.Anything, usr.ID(), mails.RecoverOTTUsage, mock.Anything).
			Return("test-token", time.Now().Add(time.Hour), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), errors.New("mail error")).Once()
		m.write.ExpectRollback()

		_, err := r.HandleRecoverPost(t.Context(), users.RecoverPostInput{
			Email: "foo@bar.com",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to send mail")
	})
}
