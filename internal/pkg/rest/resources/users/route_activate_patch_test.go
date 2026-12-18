package users_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func Test_Resource_HandleActivatePatch(t *testing.T) {
	const (
		password = "newPassword1!"
		token    = "valid-token"
	)
	activation := func(p usersPkg.UpdateParams) bool {
		return p.Password != nil && *p.Password == password && p.Active != nil && *p.Active
	}

	t.Run("sets the password, activates the account, mails a confirmation and signs in", func(t *testing.T) {
		r, m := getInstance(t)
		usr := mockUserOutput(t)
		expectMockUserForMailing(usr)
		ws := testhelpers.GetTestWorkspace(t)
		sess := &repository.Session{
			ID:         types.NewIDV7Random(),
			User:       usr.ID(),
			Expiration: time.Now().Add(time.Hour),
			Long:       true,
			Workspace:  ws.NullID(),
		}

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, token, mails.ActivateOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), mock.MatchedBy(activation), mock.Anything).
			Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).Return(usr.ID(), nil).Once()
		m.mfa.On("Required", mock.Anything, ws.ID()).Return(false, nil).Once()
		m.auth.On("CreateSession", mock.Anything, auth.CreateSessionParams{Device: auth.Device{Client: auth.Client{Kind: auth.ClientKindUnknown}}, User: usr, Long: true, Workspace: ws.NullID(), Method: auth.MethodPassword}, mock.Anything).
			Return(sess, nil).
			Once()
		m.write.ExpectCommit()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandleActivatePatch(t.Context(), users.ActivatePatchInput{
			Workspace: ws,
			Password:  password,
			Token:     token,
			Long:      true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(users.ActivatedOutput)
		require.True(t, ok)
		assert.Equal(t, users.SessionOutput{
			ID:        sess.ID,
			Token:     "jwt",
			Expire:    sess.Expiration,
			Workspace: new(ws.ID()),
		}, out.Session)
		assert.Equal(t, usr.ID(), out.User.ID)
	})

	t.Run("a workspace that requires a second factor restricts the session to adding one", func(t *testing.T) {
		r, m := getInstance(t)
		usr := mockUserOutput(t)
		expectMockUserForMailing(usr)
		ws := testhelpers.GetTestWorkspace(t)
		sess := &repository.Session{
			ID:         types.NewIDV7Random(),
			User:       usr.ID(),
			Expiration: time.Now().Add(time.Hour),
			Workspace:  ws.NullID(),
			Restricted: db.NullString(auth.RestrictedMFAEnrollment),
		}

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, token, mails.ActivateOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), mock.MatchedBy(activation), mock.Anything).
			Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.mfa.On("Required", mock.Anything, ws.ID()).Return(true, nil).Once()
		m.auth.On("CreateSession", mock.Anything, auth.CreateSessionParams{Device: auth.Device{Client: auth.Client{Kind: auth.ClientKindUnknown}},
			User:       usr,
			Workspace:  ws.NullID(),
			Method:     auth.MethodPassword,
			Restricted: auth.RestrictedMFAEnrollment,
		}, mock.Anything).
			Return(sess, nil).
			Once()
		m.write.ExpectCommit()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandleActivatePatch(t.Context(), users.ActivatePatchInput{
			Workspace: ws,
			Password:  password,
			Token:     token,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(users.ActivatedOutput)
		require.True(t, ok)
		require.NotNil(t, out.Session.Restricted)
		assert.Equal(t, auth.RestrictedMFAEnrollment, *out.Session.Restricted)
	})

	t.Run("without a workspace, the session has none", func(t *testing.T) {
		r, m := getInstance(t)
		usr := mockUserOutput(t)
		expectMockUserForMailing(usr)
		sess := &repository.Session{ID: types.NewIDV7Random(), User: usr.ID(), Expiration: time.Now()}

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, token, mails.ActivateOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), mock.MatchedBy(activation), mock.Anything).
			Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.auth.On("CreateSession", mock.Anything, auth.CreateSessionParams{Device: auth.Device{Client: auth.Client{Kind: auth.ClientKindUnknown}}, User: usr, Long: false, Workspace: types.NullIDV7{}, Method: auth.MethodPassword}, mock.Anything).
			Return(sess, nil).
			Once()
		m.write.ExpectCommit()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandleActivatePatch(t.Context(), users.ActivatePatchInput{Password: password, Token: token})
		require.NoError(t, err)
		out, ok := resp.Response.(users.ActivatedOutput)
		require.True(t, ok)
		assert.Nil(t, out.Session.Workspace)
	})

	t.Run("a session that cannot be opened activates nothing", func(t *testing.T) {
		r, m := getInstance(t)
		usr := usersMocks.NewUser(t)
		expectMockUserForMailing(usr)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, token, mails.ActivateOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), mock.MatchedBy(activation), mock.Anything).
			Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.auth.On("CreateSession", mock.Anything, auth.CreateSessionParams{Device: auth.Device{Client: auth.Client{Kind: auth.ClientKindUnknown}}, User: usr, Long: false, Workspace: types.NullIDV7{}, Method: auth.MethodPassword}, mock.Anything).
			Return(nil, db.ErrDB).
			Once()
		m.write.ExpectRollback()

		_, err := r.HandleActivatePatch(t.Context(), users.ActivatePatchInput{Password: password, Token: token})
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("an expired or used token is gone", func(t *testing.T) {
		for _, tokErr := range []error{auth.ErrExpiredOneTimeToken, auth.ErrUsedOneTimeToken, auth.ErrUsageOneTimeToken} {
			r, m := getInstance(t)
			m.write.ExpectBegin()
			m.auth.On("ParseOneTimeToken", mock.Anything, token, mails.ActivateOTTUsage, true, mock.Anything).
				Return(nil, tokErr).Once()
			m.write.ExpectRollback()

			_, err := r.HandleActivatePatch(t.Context(), users.ActivatePatchInput{Password: password, Token: token})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr, tokErr)
			assert.Equal(t, resterrors.ExpiredOTT, restErr.Type, tokErr)
		}
	})

	t.Run("a weak password is refused", func(t *testing.T) {
		r, m := getInstance(t)
		usr := usersMocks.NewUser(t)
		expectMockUserForMailing(usr)

		m.write.ExpectBegin()
		m.auth.On("ParseOneTimeToken", mock.Anything, token, mails.ActivateOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), mock.Anything, mock.Anything).
			Return(nil, auth.ErrPasswordTooShort).Once()
		m.write.ExpectRollback()

		_, err := r.HandleActivatePatch(t.Context(), users.ActivatePatchInput{Password: password, Token: token})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.NotEmpty(t, restErr.Fields["password"])
	})
}
