package users_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/testhelpers"
	cacheMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/users"
)

type mocks struct {
	adminLogs   *usersMocks.AdminLogs
	auth        *usersMocks.Auth
	cache       *cacheMocks.Storer
	mailing     *usersMocks.Mailing
	users       *usersMocks.Users
	workspaces  *usersMocks.Workspaces
	onboarding  *usersMocks.Onboarding
	mfa         *usersMocks.MFA
	signin      *usersMocks.Signin
	invitations *usersMocks.Invitations
	wsSettings  *usersMocks.WorkspaceSettings
	workHours   *usersMocks.WorkHours
	read        pgxmock.PgxConnIface
	write       pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*users.Resources, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	m := mocks{
		adminLogs:   usersMocks.NewAdminLogs(t),
		auth:        usersMocks.NewAuth(t),
		cache:       cacheMocks.NewStorer(t),
		mailing:     usersMocks.NewMailing(t),
		users:       usersMocks.NewUsers(t),
		workspaces:  usersMocks.NewWorkspaces(t),
		onboarding:  usersMocks.NewOnboarding(t),
		mfa:         usersMocks.NewMFA(t),
		signin:      usersMocks.NewSignin(t),
		invitations: usersMocks.NewInvitations(t),
		wsSettings:  usersMocks.NewWorkspaceSettings(t),
		workHours:   usersMocks.NewWorkHours(t),
		read:        readMock,
		write:       writeMock,
	}

	t.Cleanup(func() {
		m.auth.AssertExpectations(t)
		m.mailing.AssertExpectations(t)
		m.users.AssertExpectations(t)
		m.workspaces.AssertExpectations(t)
	})

	instance := users.New(m.auth, m.mailing, m.users, m.workspaces, m.onboarding, m.mfa, m.signin, m.adminLogs,
		m.invitations, m.wsSettings, m.workHours, m.cache,
		dbDriver,
		zap.NewNop())

	return instance, &m
}
