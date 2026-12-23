package workspaces_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	invMocks "busypeople.tech/server/testhelpers/mocks/internals/invitations"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/workspaces"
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
		invitations.New(m.tokens, m.invMailing, m.users, nicknames),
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
