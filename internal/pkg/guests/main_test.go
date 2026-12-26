package guests_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	guestsMocks "busypeople.tech/server/testhelpers/mocks/internals/guests"
)

type mocks struct {
	chats             *guestsMocks.Chats
	documents         *guestsMocks.Documents
	files             *guestsMocks.Files
	geoip             *guestsMocks.GeoIP
	mailing           *guestsMocks.Mailing
	plans             *guestsMocks.Plans
	settings          *guestsMocks.Settings
	users             *guestsMocks.Users
	workspaces        *guestsMocks.Workspaces
	workspaceSettings *guestsMocks.WorkspaceSettings
	workHours         *guestsMocks.WorkHours
	read              pgxmock.PgxConnIface
	write             pgxmock.PgxConnIface
	mails             []*mailing.Message
}

func getMocks(t testing.TB) *mocks {
	t.Helper()
	return &mocks{
		chats:             guestsMocks.NewChats(t),
		documents:         guestsMocks.NewDocuments(t),
		files:             guestsMocks.NewFiles(t),
		geoip:             guestsMocks.NewGeoIP(t),
		mailing:           guestsMocks.NewMailing(t),
		plans:             guestsMocks.NewPlans(t),
		settings:          guestsMocks.NewSettings(t),
		users:             guestsMocks.NewUsers(t),
		workspaces:        guestsMocks.NewWorkspaces(t),
		workspaceSettings: guestsMocks.NewWorkspaceSettings(t),
		workHours:         guestsMocks.NewWorkHours(t),
	}
}

func (m *mocks) instance(handler db.Handler) *guests.Instance {
	return guests.New(
		m.chats,
		m.documents,
		m.files,
		m.geoip,
		m.mailing,
		m.plans,
		m.settings,
		m.users,
		m.workspaces,
		m.workspaceSettings,
		m.workHours,
		handler,
		zap.NewNop(),
	)
}

func getInstance(t testing.TB) (*guests.Instance, *mocks) {
	t.Helper()
	m := getMocks(t)
	database, read, write := testhelpers.GetTestDB(t)
	m.read, m.write = read, write
	return m.instance(database), m
}

// limits sets the daily sending limits.
func (m *mocks) limits(member, workspace uint32) {
	m.settings.On("GetUint32", mock.Anything, guests.SettingsCategory, guests.SettingsMemberLimit).
		Return(member, nil).Maybe()
	m.settings.On("GetUint32", mock.Anything, guests.SettingsCategory, guests.SettingsWorkspaceLimit).
		Return(workspace, nil).Maybe()
}

// available sets the three switches of guest access.
func (m *mocks) available(ws types.IDV7, instance, plan, workspace bool) {
	m.settings.On("GetBool", mock.Anything, guests.SettingsCategory, guests.SettingsEnabled).
		Return(instance, nil).Maybe()
	ent := plans.NewEntitlements(nil)
	if !plan {
		ent = plans.NewEntitlements(plans.NewPlan(&repository.Plan{}, nil, nil))
	}
	m.plans.On("Entitlements", mock.Anything, ws).Return(ent, nil).Maybe()
	m.workspaceSettings.On("Bool", mock.Anything, ws, guests.WorkspaceEnabled).Return(workspace, nil).Maybe()
}

// inviting sets what inviting someone to a page of `ws` reads, and keeps
// the mails queued.
func (m *mocks) inviting(t testing.TB, ws, user types.IDV7) {
	t.Helper()
	m.workspaceSettings.On("Int", mock.Anything, ws, guests.WorkspaceInvitationDays).Return(int64(7), nil).Maybe()
	m.workspaceSettings.On("Bool", mock.Anything, mock.Anything, workspacesettings.UseNicknames).
		Return(true, nil).Maybe()
	m.workspaces.On("Get", mock.Anything, ws).Return(testhelpers.GetTestWorkspace(t), nil).Maybe()
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	m.workHours.On("LocationOr", mock.Anything, ws, (*string)(nil), mock.Anything).Return(paris, nil).Maybe()
	m.workspaces.On("ActiveMembersByEmail", mock.Anything, ws, mock.Anything).
		Return(func(_ context.Context, _ types.IDV7, emails []string, _ ...pgx.Tx) (map[string]types.IDV7, error) {
			out := map[string]types.IDV7{}
			for _, e := range emails {
				if e == "member@example.com" {
					out[e] = types.NewIDV7Random()
				}
			}
			return out, nil
		}).Maybe()
	m.users.On("Get", mock.Anything, user).Return(testhelpers.GetTestUser(t, user), nil).Maybe()
	m.mailing.On("Enabled", mock.Anything).Return(true).Maybe()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { m.mails = append(m.mails, args.Get(1).(*mailing.Message)) }).
		Return(types.NewIDV7Random(), nil).Maybe()
}

// manages sets who manages a page, on the replica and on the primary.
func (m *mocks) manages(ws types.IDV7, page documents.Document, err func(user types.IDV7) error) {
	m.documents.On("AccessDocument", mock.Anything, ws, mock.Anything, page.ID, documents.LevelManage).
		Return(func(_ context.Context, _ types.IDV7, v documents.Viewer, _ types.IDV7, _ documents.Level) (
			documents.Document, documents.Level, error,
		) {
			return page, documents.LevelManage, err(v.User)
		}).Maybe()
	m.documents.On("AccessDocumentInTx", mock.Anything, mock.Anything, ws, mock.Anything, page.ID,
		documents.LevelManage).
		Return(func(_ context.Context, _ pgx.Tx, _ types.IDV7, v documents.Viewer, _ types.IDV7, _ documents.Level) (
			documents.Document, documents.Level, error,
		) {
			return page, documents.LevelManage, err(v.User)
		}).Maybe()
}

func always(err error) func(types.IDV7) error { return func(types.IDV7) error { return err } }

// insert runs the queries preparing a real database.
func insert(t testing.TB, tx pgx.Tx, query string, args ...any) {
	t.Helper()
	_, err := tx.Exec(t.Context(), query, args...)
	require.NoError(t, err)
}
