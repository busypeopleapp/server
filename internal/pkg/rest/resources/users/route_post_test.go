package users_test

import (
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	restMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/users"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

const newEmail = "alice@example.com"

// postInput is a creation by an instance admin, in the workspaces given.
func postInput(workspaces ...types.IDV7) users.PostInput {
	in := users.PostInput{Email: newEmail, FirstName: "Alice", LastName: "Anderson", Workspaces: workspaces}
	in.Session.User = types.NewIDV7Random()
	return in
}

func Test_Resource_HandlePost(t *testing.T) {
	workspace := func(t *testing.T, m *mocks, name string) *wsMocks.Workspace {
		t.Helper()
		id := types.NewIDV7Random()
		ws := wsMocks.NewWorkspace(t)
		ws.On("ID").Return(id).Maybe()
		ws.On("Name").Return(name).Maybe()
		m.workspaces.On("Get", mock.Anything, id).Return(ws, nil).Maybe()
		return ws
	}
	// expectAccount expects the account created, in French, with its names.
	expectAccount := func(t *testing.T, m *mocks, in users.PostInput) *usersMocks.User {
		t.Helper()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(types.NewIDV7Random()).Maybe()
		m.wsSettings.On("String", mock.Anything, in.Workspaces[0], workspacesettings.DefaultLocale).
			Return("fr_FR", nil).Once()
		m.users.On("Create", mock.Anything, usersPkg.CreateParams{
			Email: newEmail, Locale: repository.LocaleFrFR, Admin: &in.Session.User,
		}, mock.Anything).Return(usr, nil).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, mock.MatchedBy(func(n usersPkg.Names) bool {
			return *n.FirstName == "Alice" && *n.LastName == "Anderson"
		}), mock.Anything).Return(usersPkg.Names{}, nil).Once()
		return usr
	}
	expectMember := func(
		m *mocks,
		in users.PostInput,
		ws *wsMocks.Workspace,
		usr *usersMocks.User,
		invited bool,
		err error,
	) {
		m.workspaces.On("AddMember", mock.Anything, mock.MatchedBy(func(p wsPkg.AddMemberParams) bool {
			return p.Workspace == ws.ID() && p.User == usr.ID() && p.Invited == invited && !p.Admin &&
				*p.Names.FirstName == "Alice" && *p.Names.LastName == "Anderson" && *p.Actor == in.Session.User
		}), mock.Anything).Return(err).Once()
	}
	// expectOutput gives the user what the response reads.
	expectOutput := func(usr *usersMocks.User) {
		read := testhelpers.GetTestUser(t)
		usr.On("ForgetCache", mock.Anything).Once()
		usr.On("Bot").Return(false)
		usr.On("Email").Return(newEmail)
		usr.On("InstanceAdmin").Return(false)
		usr.On("Active").Return(false)
		usr.On("HasPassword").Return(false)
		usr.On("CreatedAt").Return(read.CreatedAt())
		usr.On("UpdatedAt").Return(read.UpdatedAt())
		usr.On("Locale").Return(read.Locale())
		usr.On("TimeZone").Return((*string)(nil))
	}
	refused := func(t *testing.T, err error, typ resterrors.ErrorType, field string) *resterrors.Error {
		t.Helper()
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, typ, restErr.Type)
		if field != "" {
			assert.Contains(t, restErr.Fields, field)
		}
		return restErr
	}

	t.Run("with mailing, joins every workspace and is invited to the first", func(t *testing.T) {
		r, m := getInstance(t)
		acme, apollo := workspace(t, m, "Acme"), workspace(t, m, "Apollo")
		in := postInput(acme.ID(), apollo.ID(), acme.ID())
		m.write.ExpectBegin()
		usr := expectAccount(t, m, in)
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		expectMember(m, in, acme, usr, true, nil)
		expectMember(m, in, apollo, usr, false, nil)
		m.invitations.On("Invite", mock.Anything, invitations.Params{
			Workspace: acme, User: usr, Inviter: in.Session.User, Mail: true,
		}, mock.Anything).Return("", nil).Once()
		m.write.ExpectCommit()
		expectOutput(usr)

		resp, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(users.PostOutput)
		require.True(t, ok)
		assert.Equal(t, usr.ID(), out.ID)
		assert.Equal(t, newEmail, out.Email)
		assert.Empty(t, out.ActivationLink, "the link is mailed")
	})

	t.Run("without mailing, the response carries the activation link", func(t *testing.T) {
		r, m := getInstance(t)
		acme := workspace(t, m, "Acme")
		in := postInput(acme.ID())
		m.write.ExpectBegin()
		usr := expectAccount(t, m, in)
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		expectMember(m, in, acme, usr, false, nil)
		m.invitations.On("Invite", mock.Anything, mock.MatchedBy(func(p invitations.Params) bool { return !p.Mail }),
			mock.Anything).Return("https://acme.example.com/activate/tok", nil).Once()
		m.write.ExpectCommit()
		expectOutput(usr)

		resp, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(users.PostOutput)
		require.True(t, ok)
		assert.Equal(t, "https://acme.example.com/activate/tok", out.ActivationLink)
	})

	t.Run("an instance admin is made by an update, which logs it", func(t *testing.T) {
		r, m := getInstance(t)
		acme := workspace(t, m, "Acme")
		in := postInput(acme.ID())
		in.InstanceAdmin = true
		m.write.ExpectBegin()
		usr := expectAccount(t, m, in)
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), usersPkg.UpdateParams{
			InstanceAdmin: new(true), Admin: &in.Session.User,
		}, mock.Anything).Return(usr, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		expectMember(m, in, acme, usr, true, nil)
		m.invitations.On("Invite", mock.Anything, mock.Anything, mock.Anything).Return("", nil).Once()
		m.write.ExpectCommit()
		expectOutput(usr)

		_, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("no workspace names the field", func(t *testing.T) {
		r, _ := getInstance(t)
		_, err := r.HandlePost(t.Context(), postInput())
		refused(t, err, resterrors.InvalidRequest, "workspaces")
	})

	t.Run("an unknown workspace names the field, before any change", func(t *testing.T) {
		r, m := getInstance(t)
		unknown := types.NewIDV7Random()
		m.workspaces.On("Get", mock.Anything, unknown).Return(nil, wsPkg.ErrNoSuchWorkspace).Once()
		_, err := r.HandlePost(t.Context(), postInput(workspace(t, m, "Acme").ID(), unknown))
		refused(t, err, resterrors.InvalidRequest, "workspaces")
	})

	t.Run("an unknown locale is refused", func(t *testing.T) {
		r, _ := getInstance(t)
		in := postInput(types.NewIDV7Random())
		in.Locale = "xx_XX"
		_, err := r.HandlePost(t.Context(), in)
		refused(t, err, resterrors.InvalidRequest, "locale")
	})

	t.Run("an address already used is a conflict and changes nothing", func(t *testing.T) {
		r, m := getInstance(t)
		in := postInput(workspace(t, m, "Acme").ID())
		in.Locale = repository.LocaleEnUS
		m.write.ExpectBegin()
		m.users.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, usersPkg.ErrEmailAlreadyExists).Once()
		m.write.ExpectRollback()
		_, err := r.HandlePost(t.Context(), in)
		refused(t, err, resterrors.Conflict, "")
	})

	t.Run("the errors of joining a workspace name it, and roll back", func(t *testing.T) {
		for name, tt := range map[string]struct {
			err   error
			typ   resterrors.ErrorType
			field string
		}{
			"quota":  {wsPkg.ErrQuota, resterrors.PlanQuota, ""},
			"domain": {wsPkg.ErrEmailDomainNotAllowed, resterrors.InvalidRequest, "email"},
			"names":  {&wsPkg.MemberNameError{Field: "title", Disabled: true}, resterrors.InvalidRequest, "title"},
		} {
			t.Run(name, func(t *testing.T) {
				r, m := getInstance(t)
				acme, apollo := workspace(t, m, "Acme"), workspace(t, m, "Apollo")
				in := postInput(acme.ID(), apollo.ID())
				m.write.ExpectBegin()
				usr := expectAccount(t, m, in)
				m.mailing.On("Enabled", mock.Anything).Return(true).Once()
				expectMember(m, in, acme, usr, true, nil)
				expectMember(m, in, apollo, usr, false, tt.err)
				m.write.ExpectRollback()

				_, err := r.HandlePost(t.Context(), in)
				restErr := refused(t, err, tt.typ, tt.field)
				assert.Contains(t, restErr.Details, "workspace: Apollo")
			})
		}
	})

	t.Run("a workspace deleted meanwhile names the field", func(t *testing.T) {
		r, m := getInstance(t)
		acme := workspace(t, m, "Acme")
		in := postInput(acme.ID())
		m.write.ExpectBegin()
		usr := expectAccount(t, m, in)
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		expectMember(m, in, acme, usr, true, wsPkg.ErrNoSuchWorkspace)
		m.write.ExpectRollback()
		_, err := r.HandlePost(t.Context(), in)
		refused(t, err, resterrors.InvalidRequest, "workspaces")
	})

	t.Run("a failed invitation rolls back", func(t *testing.T) {
		r, m := getInstance(t)
		acme := workspace(t, m, "Acme")
		in := postInput(acme.ID())
		m.write.ExpectBegin()
		usr := expectAccount(t, m, in)
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		expectMember(m, in, acme, usr, true, nil)
		m.invitations.On("Invite", mock.Anything, mock.Anything, mock.Anything).Return("", assert.AnError).Once()
		m.write.ExpectRollback()
		_, err := r.HandlePost(t.Context(), in)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func Test_Resource_HandlePost_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	database := db.NewDB(tx, tx)
	store := testhelpers.NewMemoryStore()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, tx.QueryRow(t.Context(), sql, args...).Scan(&n))
		return n
	}
	workspaces := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
	for _, id := range workspaces {
		exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Joined', $2)`, id, id.String())
	}

	userLogs, wsLogs := usersMocks.NewAdminLogs(t), wsMocks.NewAdminLogs(t)
	userLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
	wsLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
	userBroker, wsBroker := usersMocks.NewBroker(t), wsMocks.NewBroker(t)
	userBroker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil)
	wsBroker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil)
	wsSettings := wsMocks.NewWorkspaceSettings(t)
	wsSettings.On("DisabledNameField", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return("", nil)
	wsSettings.On("EmailDomains", mock.Anything, mock.Anything).Return(nil, nil)

	mailing := restMocks.NewMailing(t)
	mailing.On("Enabled", mock.Anything).Return(true)
	invite := restMocks.NewInvitations(t)
	auth := restMocks.NewAuth(t)
	r := users.New(
		auth,
		mailing,
		usersPkg.New(userLogs, userBroker, store, database, zap.NewNop()),
		wsPkg.New(
			wsLogs,
			wsBroker,
			wsMocks.NewPlans(t),
			wsMocks.NewSettings(t),
			wsSettings,
			store,
			database,
			zap.NewNop(),
		),
		restMocks.NewOnboarding(t),
		restMocks.NewMFA(t),
		restMocks.NewSignin(t),
		restMocks.NewAdminLogs(t),
		invite,
		restMocks.NewWorkspaceSettings(t),
		restMocks.NewWorkHours(t),
		store,
		database,
		zap.NewNop(),
	)
	in := postInput(workspaces...)
	in.Email = types.NewIDV7Random().String() + "@example.com"
	in.Locale, in.InstanceAdmin = repository.LocaleFrFR, true
	accounts := func() int { return count(`SELECT COUNT(*) FROM users WHERE email = $1`, in.Email) }

	// The last step fails, once the user is in both workspaces.
	invite.On("Invite", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			p, ok := args.Get(1).(invitations.Params)
			require.True(t, ok)
			inTx, ok := args.Get(2).(pgx.Tx)
			require.True(t, ok)
			var n int
			require.NoError(t, inTx.QueryRow(t.Context(),
				`SELECT COUNT(*) FROM users_workspaces WHERE "user" = $1`, p.User.ID()).Scan(&n))
			assert.Equal(t, 2, n)
		}).Return("", assert.AnError).Once()
	_, err := r.HandlePost(t.Context(), in)
	require.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, accounts(), "no user is left behind")
	assert.Zero(t, count(`SELECT COUNT(*) FROM users_workspaces WHERE workspace = ANY($1)`, workspaces))

	// The same creation then works.
	invite.On("Invite", mock.Anything, mock.Anything, mock.Anything).Return("", nil).Once()
	resp, err := r.HandlePost(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(users.PostOutput)
	require.True(t, ok)
	assert.True(t, out.InstanceAdmin)
	assert.False(t, out.Active)
	assert.Equal(t, "fr_FR", out.Locale)
	assert.Equal(t, 1, accounts())
	assert.Equal(t, 2, count(`SELECT COUNT(*) FROM users_workspaces WHERE "user" = $1 AND active`, out.ID))
	assert.Equal(t, 1, count(
		`SELECT COUNT(*) FROM users_workspaces WHERE "user" = $1 AND workspace = $2 AND invited_at IS NOT NULL`,
		out.ID, workspaces[0]), "invited to the first")

	_, err = r.HandlePost(t.Context(), in)
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, resterrors.Conflict, restErr.Type)
}
