package signin_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_LDAPSignIn(t *testing.T) {
	params := func(m *mocks) signin.LDAPParams {
		return signin.LDAPParams{Workspace: m.ws, Email: "Foo@Bar.com", Password: "secret", Address: "192.0.2.1"}
	}

	t.Run("a first sign-in on a verified domain links the identity", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m)
		method := connections.Method(c)
		usr := account(t, m, true)
		m.wsSettings.On("EmailAllowed", mock.Anything, m.ws, "foo@bar.com").Return(true, nil).Once()
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil).Once()
		m.domains.EXPECT().Covers(mock.Anything, m.ws, mock.Anything).Return(true, nil)
		m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, "Foo@Bar.com", "secret").
			Return(connections.LDAPEntry{DN: "CN=Foo", ID: "entryUUID:1", Email: "foo@bar.com"}, nil).Once()
		expectNoIdentity(m, method, "entryUUID:1")
		connID := types.NewNullIDV7FromIDV7(&c.ID)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), method, "entryUUID:1", "foo@bar.com", connID, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				method, "entryUUID:1", connID, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")))
		m.write.ExpectCommit()

		signed, err := i.LDAPSignIn(t.Context(), params(m))
		require.NoError(t, err)
		assert.Equal(t, method, signed.Provider)
		assert.Equal(t, usr.ID(), signed.User.ID())
	})

	t.Run("an email no LDAP connection covers signs in with its password", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m)
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil).Once()
		m.domains.EXPECT().Covers(mock.Anything, m.ws, "Foo@Bar.com").Return(false, nil).Once()
		_, err := i.LDAPSignIn(t.Context(), params(m))
		require.ErrorIs(t, err, signin.ErrNoLDAP)

		i, m = getInstance(t)
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return(nil, nil).Once()
		_, err = i.LDAPSignIn(t.Context(), params(m))
		require.ErrorIs(t, err, signin.ErrNoLDAP)
	})

	t.Run("a user no directory knows signs in with their password", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m)
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil).Once()
		m.domains.EXPECT().Covers(mock.Anything, m.ws, mock.Anything).Return(true, nil).Once()
		m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, mock.Anything, mock.Anything).
			Return(connections.LDAPEntry{}, connections.ErrDirectoryNoUser).Once()
		_, err := i.LDAPSignIn(t.Context(), params(m))
		require.ErrorIs(t, err, signin.ErrNoLDAP)
	})

	for name, tc := range map[string]struct {
		err, want error
	}{
		"a wrong password":       {err: connections.ErrDirectoryBadPassword, want: signin.ErrBadCredentials},
		"a directory that fails": {err: errors.New("boom"), want: signin.ErrDirectoryUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			c := ldapConnection(m)
			m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil).Once()
			m.domains.EXPECT().Covers(mock.Anything, m.ws, mock.Anything).Return(true, nil).Once()
			m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, mock.Anything, mock.Anything).
				Return(connections.LDAPEntry{}, tc.err).Once()
			_, err := i.LDAPSignIn(t.Context(), params(m))
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("a chosen connection is tried, on any domain", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m)
		m.conns.EXPECT().GetByID(mock.Anything, c.ID).Return(c, nil).Once()
		m.conns.EXPECT().MethodAllowed(mock.Anything, m.ws, connections.Method(c)).Return(true, nil).Once()
		m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, mock.Anything, mock.Anything).
			Return(connections.LDAPEntry{}, connections.ErrDirectoryNoUser).Once()
		p := params(m)
		p.Connection = types.NewNullIDV7FromIDV7(&c.ID)
		_, err := i.LDAPSignIn(t.Context(), p)
		require.ErrorIs(t, err, signin.ErrBadCredentials)
	})

	t.Run("a chosen connection must be an LDAP one of the workspace, turned on", func(t *testing.T) {
		i, m := getInstance(t)
		other := ldapConnection(m)
		other.Workspace = types.NewIDV7Random()
		saml := ldapConnection(m)
		saml.Kind = connections.KindSAML
		off := ldapConnection(m)
		m.conns.EXPECT().GetByID(mock.Anything, other.ID).Return(other, nil).Once()
		m.conns.EXPECT().GetByID(mock.Anything, saml.ID).Return(saml, nil).Once()
		m.conns.EXPECT().GetByID(mock.Anything, off.ID).Return(off, nil).Once()
		m.conns.EXPECT().MethodAllowed(mock.Anything, m.ws, connections.Method(off)).Return(false, nil).Once()

		for c, want := range map[types.IDV7]error{
			other.ID: signin.ErrBadCredentials, saml.ID: signin.ErrBadCredentials, off.ID: signin.ErrNotAllowed,
		} {
			p := params(m)
			p.Connection = types.NewNullIDV7FromIDV7(&c)
			_, err := i.LDAPSignIn(t.Context(), p)
			require.ErrorIs(t, err, want)
		}
	})

	t.Run("limits the attempts of an email", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m)
		m.conns.EXPECT().Usable(mock.Anything, m.ws).Return([]connections.Connection{c}, nil)
		m.domains.EXPECT().Covers(mock.Anything, m.ws, mock.Anything).Return(true, nil)
		m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, mock.Anything, mock.Anything).
			Return(connections.LDAPEntry{}, connections.ErrDirectoryBadPassword).Times(signin.MaxLDAPAttemptsPerAccount)
		for range signin.MaxLDAPAttemptsPerAccount {
			_, err := i.LDAPSignIn(t.Context(), params(m))
			require.ErrorIs(t, err, signin.ErrBadCredentials)
		}
		_, err := i.LDAPSignIn(t.Context(), params(m))
		require.ErrorIs(t, err, signin.ErrTooManyAttempts)
	})
}

func TestInstance_ReauthLDAP(t *testing.T) {
	expect := func(t *testing.T, m *mocks, c connections.Connection, user types.IDV7) {
		t.Helper()
		method := connections.Method(c)
		m.conns.EXPECT().MethodAllowed(mock.Anything, m.ws, method).Return(true, nil).Once()
		m.read.ExpectQuery("-- name: SelectAuthIdentityByUserProvider").WithArgs(user, method).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), user, method,
				"entryUUID:1", types.NewNullIDV7FromIDV7(&c.ID), "foo@bar.com", time.Now(), db.FromTimePTR(nil),
				db.NullString("")))
		m.conns.EXPECT().GetByID(mock.Anything, c.ID).Return(c, nil).Once()
	}

	t.Run("checks the directory password of the identity", func(t *testing.T) {
		i, m := getInstance(t)
		c := ldapConnection(m)
		user := types.NewIDV7Random()
		ws := types.NewNullIDV7FromIDV7(&m.ws)
		for _, tc := range []struct {
			entry connections.LDAPEntry
			err   error
			want  bool
		}{
			{entry: connections.LDAPEntry{ID: "entryUUID:1"}, want: true},
			{entry: connections.LDAPEntry{ID: "entryUUID:2"}},
			{err: connections.ErrDirectoryBadPassword},
		} {
			expect(t, m, c, user)
			m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, "foo@bar.com", "secret").Return(tc.entry, tc.err).Once()
			ok, err := i.ReauthLDAP(t.Context(), user, ws, connections.Method(c), "secret")
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		}

		expect(t, m, c, user)
		m.conns.EXPECT().AuthenticateLDAP(mock.Anything, c, mock.Anything, mock.Anything).
			Return(connections.LDAPEntry{}, errors.New("boom")).Once()
		_, err := i.ReauthLDAP(t.Context(), user, ws, connections.Method(c), "secret")
		require.ErrorIs(t, err, signin.ErrDirectoryUnavailable)
	})

	t.Run("other methods are not LDAP", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewNullIDV7FromIDV7(&m.ws)
		_, err := i.ReauthLDAP(t.Context(), types.NewIDV7Random(), ws, "password", "secret")
		require.ErrorIs(t, err, signin.ErrNotAllowed)
		_, err = i.ReauthLDAP(t.Context(), types.NewIDV7Random(), types.NullIDV7{},
			connections.Method(ldapConnection(m)), "secret")
		require.ErrorIs(t, err, signin.ErrNotAllowed)
	})
}

func TestInstance_CheckSessionLDAP(t *testing.T) {
	for name, tc := range map[string]struct {
		entry connections.LDAPEntry
		err   error
		want  error
	}{
		"the directory still knows the user": {entry: connections.LDAPEntry{ID: "entryUUID:1"}},
		"the directory no longer knows them": {err: connections.ErrDirectoryNoUser, want: signin.ErrSessionRevoked},
		"another user has the email":         {entry: connections.LDAPEntry{ID: "entryUUID:2"}, want: signin.ErrSessionRevoked},
		"a directory down lets it go on":     {err: errors.New("boom")},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			c := ldapConnection(m)
			method := connections.Method(c)
			user := types.NewIDV7Random()
			m.conns.EXPECT().MethodAllowed(mock.Anything, m.ws, method).Return(true, nil).Once()
			m.read.ExpectQuery("-- name: SelectAuthIdentityByUserProvider").WithArgs(user, method).
				WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), user, method,
					"entryUUID:1", types.NewNullIDV7FromIDV7(&c.ID), "foo@bar.com", time.Now(), db.FromTimePTR(nil),
					db.NullString("")))
			m.conns.EXPECT().GetByID(mock.Anything, c.ID).Return(c, nil).Once()
			m.conns.EXPECT().FindLDAP(mock.Anything, c, "foo@bar.com").Return(tc.entry, tc.err).Once()

			err := i.CheckSession(t.Context(), user, types.NewNullIDV7FromIDV7(&m.ws), method)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}
}

// ldapConnection is an LDAP connection of the test workspace.
func ldapConnection(m *mocks) connections.Connection {
	return connections.Connection{
		ID: types.NewIDV7Random(), Workspace: m.ws, Kind: connections.KindLDAP, Name: "Acme AD", Enabled: true,
		LDAP: &connections.LDAPConfig{URL: "ldaps://dc1.example.com"},
	}
}
