package workspaces_test

import (
	"cmp"
	"context"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	invMocks "busypeople.tech/server/testhelpers/mocks/internals/invitations"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/workspaces"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

type mocks struct {
	ws           *wsMocks.Workspaces
	wsSettings   *wsMocks.WorkspaceSettings
	workHours    *wsMocks.WorkHours
	plans        *wsMocks.Plans
	storage      *wsMocks.Storage
	chats        *wsMocks.Chats
	projects     *wsMocks.Projects
	documents    *wsMocks.Counter
	users        *wsMocks.Users
	auth         *wsMocks.Auth
	tokens       *invMocks.Auth
	invMailing   *invMocks.Mailing
	mailing      *wsMocks.Mailing
	instance     *wsMocks.InstanceSettings
	groups       *wsMocks.Groups
	pulse        *wsMocks.Pulse
	pictures     *wsMocks.Pictures
	erasures     *wsMocks.Erasures
	integrations *wsMocks.Integrations
	mfa          *wsMocks.MFA
	signin       *wsMocks.SignIn
	domains      *wsMocks.Domains
	connections  *wsMocks.Connections
	adminLogs    *wsMocks.AdminLogs
	emoji        *wsMocks.Emoji
	write        pgxmock.PgxConnIface

	// locale is the workspaces' default language, en_US when empty, and
	// localeErr the error reading it.
	locale    string
	localeErr error
}

func getInstance(t testing.TB) (*workspaces.Resources, *mocks) {
	t.Helper()

	dbDriver, _, writeMock := testhelpers.GetTestDB(t)

	m := mocks{
		ws:           wsMocks.NewWorkspaces(t),
		wsSettings:   wsMocks.NewWorkspaceSettings(t),
		workHours:    wsMocks.NewWorkHours(t),
		plans:        wsMocks.NewPlans(t),
		storage:      wsMocks.NewStorage(t),
		chats:        wsMocks.NewChats(t),
		projects:     wsMocks.NewProjects(t),
		documents:    wsMocks.NewCounter(t),
		users:        wsMocks.NewUsers(t),
		auth:         wsMocks.NewAuth(t),
		tokens:       invMocks.NewAuth(t),
		invMailing:   invMocks.NewMailing(t),
		mailing:      wsMocks.NewMailing(t),
		instance:     wsMocks.NewInstanceSettings(t),
		groups:       wsMocks.NewGroups(t),
		pulse:        wsMocks.NewPulse(t),
		pictures:     wsMocks.NewPictures(t),
		erasures:     wsMocks.NewErasures(t),
		integrations: wsMocks.NewIntegrations(t),
		mfa:          wsMocks.NewMFA(t),
		signin:       wsMocks.NewSignIn(t),
		domains:      wsMocks.NewDomains(t),
		connections:  wsMocks.NewConnections(t),
		adminLogs:    wsMocks.NewAdminLogs(t),
		emoji:        wsMocks.NewEmoji(t),
		write:        writeMock,
	}

	t.Cleanup(func() {
		m.ws.AssertExpectations(t)
	})

	// Nicknames are used unless a test says otherwise.
	nicknames := invMocks.NewWorkspaceSettings(t)
	nicknames.On("Bool", mock.Anything, mock.Anything, workspacesettings.UseNicknames).Return(true, nil).Maybe()
	hours := invMocks.NewWorkHours(t)
	hours.On("LocationOr", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(time.UTC, nil).Maybe()
	// Workspaces are in English unless a test sets locale or localeErr.
	m.wsSettings.EXPECT().String(mock.Anything, mock.Anything, workspacesettings.DefaultLocale).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (string, error) {
			return cmp.Or(m.locale, "en_US"), m.localeErr
		}).Maybe()
	m.wsSettings.EXPECT().MemberLocale(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ types.IDV7, own string) (repository.Locale, error) {
			return repository.Locale(cmp.Or(own, m.locale, "en_US")), m.localeErr
		}).Maybe()
	instance := workspaces.New(
		m.ws,
		m.wsSettings,
		m.workHours,
		m.plans,
		m.storage,
		m.chats,
		m.projects,
		m.documents,
		m.users,
		m.auth,
		m.mailing,
		m.instance,
		m.groups,
		m.pulse,
		m.pictures,
		m.erasures,
		m.integrations,
		m.mfa,
		m.signin,
		m.domains,
		m.connections,
		m.adminLogs,
		m.emoji,
		invitations.New(m.tokens, m.invMailing, m.users, nicknames, hours),
		rest.Config{PublicURL: "https://api.example.com"},
		dbDriver,
		zap.NewNop(),
	)

	return instance, &m
}

// expectPerson makes the user a person, not a bot, for the routes that
// refuse to manage an integration's bot.
func expectPerson(t testing.TB, m *mocks, user types.IDV7) {
	t.Helper()
	m.users.On("Get", mock.Anything, user).Return(testhelpers.GetTestUser(t, user), nil).Once()
}

// tooSoon sets that an invitation to a member of `ws` was sent too
// recently, asked for by `inviter`, whose time zone is `zone`: the message
// is told in `location`.
func (m *mocks) tooSoon(
	t testing.TB,
	ws, member, inviter types.IDV7,
	next time.Time,
	zone *string,
	location string,
) {
	t.Helper()
	loc, err := time.LoadLocation(location)
	require.NoError(t, err)
	m.ws.On("MarkInvited", mock.Anything, ws, member, mock.Anything).
		Return(&wsPkg.InvitationTooSoonError{Next: next}).Once()
	usr := usersMocks.NewUser(t)
	usr.On("TimeZone").Return(zone).Once()
	m.users.On("Get", mock.Anything, inviter).Return(usr, nil).Once()
	m.workHours.On("Location", mock.Anything, ws, zone).Return(loc, nil).Once()
}
