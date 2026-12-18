package mfa_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cacheMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	mfaMocks "busypeople.tech/server/testhelpers/mocks/internals/mfa"
)

var (
	factorColumns = []string{
		"id", "user", "kind", "name", "totp_secret", "totp_last_step", "created", "last_used",
		"webauthn_credential_id", "webauthn_credential",
	}
	browserColumns = []string{"id", "user", "workspace", "token_hash", "user_agent", "created", "last_used"}
)

type mocks struct {
	adminLogs  *mfaMocks.AdminLogs
	settings   *mfaMocks.Settings
	wsSettings *mfaMocks.WorkspaceSettings
	workspaces *mfaMocks.Workspaces
	users      *mfaMocks.Users
	mailing    *mfaMocks.Mailing
	store      *cacheMocks.Storer
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*mfa.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs:  mfaMocks.NewAdminLogs(t),
		settings:   mfaMocks.NewSettings(t),
		wsSettings: mfaMocks.NewWorkspaceSettings(t),
		workspaces: mfaMocks.NewWorkspaces(t),
		users:      mfaMocks.NewUsers(t),
		mailing:    mfaMocks.NewMailing(t),
		store:      cacheMocks.NewStorer(t),
		read:       read,
		write:      write,
	}
	key := settings.SensitiveKey(strings.Repeat("k", 32))
	m.mailing.EXPECT().Enabled(mock.Anything).Return(false).Maybe()
	return mfa.New(m.adminLogs, m.settings, m.wsSettings, m.workspaces, m.users, m.mailing, dbDriver, key, m.store,
		zap.NewNop()), m
}

// expectMail turns the mails on, and expects one of template to user (the
// test user's account), whose subject it returns once sent.
func expectMail(t *testing.T, m *mocks, user types.IDV7, template string) func() string {
	t.Helper()
	m.mailing.ExpectedCalls = nil
	m.mailing.EXPECT().Enabled(mock.Anything).Return(true).Once()
	usr := testhelpers.GetTestUser(t)
	m.users.EXPECT().Get(mock.Anything, user).Return(usr, nil).Once()
	var subject string
	m.mailing.EXPECT().NewMail(mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
		return msg.Template == template && msg.Recipient == usr.ID()
	})).RunAndReturn(func(_ context.Context, msg *mailing.Message, _ ...pgx.Tx) (types.IDV7, error) {
		subject = msg.Subject
		return types.NewIDV7Random(), nil
	}).Once()
	return func() string { return subject }
}

// totpOn turns authenticator apps on or off on the instance, security
// keys off.
func totpOn(m *mocks, on bool) {
	kindsOn(m, on, false)
}

// kindsOn turns authenticator apps and security keys on or off on the
// instance.
func kindsOn(m *mocks, totp, webauthn bool) {
	m.settings.On("GetBool", mock.Anything, mfa.SettingsCategory, mfa.SettingTOTP).Return(totp, nil).Maybe()
	m.settings.On("GetBool", mock.Anything, mfa.SettingsCategory, mfa.SettingWebAuthn).Return(webauthn, nil).Maybe()
}

// enrolled is an authenticator app enrollment and what the cache kept of
// it.
type enrolled struct {
	enrollment mfa.Enrollment
	secret     []byte
	sealed     string
	cached     []byte
}

// code is a code the app of e shows now.
func (e enrolled) code() string {
	return mfa.TOTPCode(e.secret, mfa.TOTPStep(time.Now()))
}

// enroll starts adding an authenticator app for user and returns it.
func enroll(t *testing.T, i *mfa.Instance, m *mocks, user types.IDV7) enrolled {
	t.Helper()
	var e enrolled
	m.store.On("Set", mock.Anything, mock.MatchedBy(func(k string) bool {
		return strings.HasPrefix(k, "mfa_enrollment:")
	}), mock.Anything, 10*time.Minute).Return(nil).Run(func(args mock.Arguments) {
		var err error
		e.cached, err = json.Marshal(args.Get(2))
		require.NoError(t, err)
	}).Once()
	m.settings.On("GetString", mock.Anything, settings.CommonCategory, settings.CommonAppDomain).
		Return("app.example.com", nil).Once()

	var err error
	e.enrollment, err = i.StartTOTP(t.Context(), user, "foo@bar.com")
	require.NoError(t, err)
	e.secret, err = mfa.DecodeTOTPSecret(e.enrollment.Secret)
	require.NoError(t, err)
	var cached struct {
		Secret string `json:"secret"`
	}
	require.NoError(t, json.Unmarshal(e.cached, &cached))
	e.sealed = cached.Secret
	return e
}

// expectCached makes the cache answer key's reads with the JSON value.
func expectCached(t *testing.T, m *mocks, prefix string, value []byte) {
	t.Helper()
	m.store.On("Get", mock.Anything, mock.MatchedBy(func(k string) bool {
		return strings.HasPrefix(k, prefix)
	}), mock.Anything).Return(nil).Run(func(args mock.Arguments) {
		require.NoError(t, json.Unmarshal(value, args.Get(2)))
	}).Once()
}

// expectFactors makes the user's factors read the given rows.
func expectFactors(m *mocks, user types.IDV7, rows *pgxmock.Rows) {
	m.read.ExpectQuery("-- name: SelectMFAFactorsByUser").WithArgs(user).WillReturnRows(rows)
}

// totpRow is an authenticator app of user, its secret sealed.
func totpRow(rows *pgxmock.Rows, user types.IDV7, sealed string, lastStep int64) *pgxmock.Rows {
	return rows.AddRow(types.NewIDV7Random(), user, mfa.KindTOTP, "Phone", db.FromString(sealed), lastStep,
		time.Now(), db.FromTimePTR(nil), nil, nil)
}
