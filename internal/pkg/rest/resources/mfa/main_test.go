package mfa_test

import (
	"testing"
	"time"

	"go.uber.org/zap"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/mfa"
	"busypeople.tech/server/testhelpers"
	mfaMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/mfa"
)

type mocks struct {
	auth *mfaMocks.Auth
	mfa  *mfaMocks.MFA
}

func getInstance(t testing.TB) (*mfa.Resources, *mocks) {
	t.Helper()
	m := &mocks{auth: mfaMocks.NewAuth(t), mfa: mfaMocks.NewMFA(t)}
	return mfa.New(m.auth, m.mfa, zap.NewNop()), m
}

// caller is the test user with a session that signed in authenticatedAgo,
// with a second factor or not.
func caller(t *testing.T, authenticatedAgo time.Duration, passedMFA bool) auth.AuthenticatedUser {
	t.Helper()
	var u auth.AuthenticatedUser
	u.User = testhelpers.GetTestUser(t)
	sess := *testhelpers.GetTestSession(t)
	sess.AuthenticatedAt = time.Now().Add(-authenticatedAgo)
	sess.Mfa = passedMFA
	u.Session = sess
	return u
}

// restricted is the session of a user who signed in a workspace that
// requires a second factor they have not added yet.
func restricted(t *testing.T) auth.AuthenticatedUser {
	t.Helper()
	u := caller(t, time.Minute, false)
	u.Session.Restricted = db.NullString(authPkg.RestrictedMFAEnrollment)
	return u
}
