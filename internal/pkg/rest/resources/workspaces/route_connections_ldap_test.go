package workspaces_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_ConnectionsLDAP(t *testing.T) {
	wsID, adminID := types.NewIDV7Random(), types.NewIDV7Random()
	conn := connections.Connection{
		ID: types.NewIDV7Random(), Workspace: wsID, Kind: connections.KindLDAP, Name: "Acme AD",
		Created: time.Now(), Updated: time.Now(),
		LDAP: &connections.LDAPConfig{
			URL: "ldaps://dc1.example.com", BindDN: "CN=svc,DC=example,DC=com", BindPassword: "secret",
			BaseDN: "DC=example,DC=com",
		},
	}
	ldapInput := func() *workspaces.ConnectionLDAPInput {
		return &workspaces.ConnectionLDAPInput{
			URL: "ldaps://dc1.example.com", BindDN: "CN=svc,DC=example,DC=com", BindPassword: "secret",
			BaseDN: "DC=example,DC=com",
		}
	}
	postInput := func(t *testing.T) workspaces.PostConnectionInput {
		var in workspaces.PostConnectionInput
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, adminID)
		in.Kind, in.Name, in.LDAP = connections.KindLDAP, "Acme AD", ldapInput()
		return in
	}
	testInput := func(t *testing.T, email string) workspaces.PostConnectionTestInput {
		var in workspaces.PostConnectionTestInput
		in.WorkspaceID, in.ConnectionID, in.Email = wsID, conn.ID, email
		in.User = testhelpers.GetTestUser(t, adminID)
		return in
	}
	fields := func(t *testing.T, err error) map[string][]string {
		t.Helper()
		e, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok, err)
		return e.Fields
	}

	t.Run("adds an LDAP identity provider, without its password", func(t *testing.T) {
		r, m := getInstance(t)
		m.connections.EXPECT().Create(mock.Anything, wsID, mock.MatchedBy(func(p connections.Params) bool {
			return p.Kind == connections.KindLDAP && p.OIDC == nil && p.LDAP.BindPassword == "secret"
		}), adminID).Return(conn, nil).Once()
		m.connections.EXPECT().Unavailable(mock.Anything, wsID, connections.KindLDAP).Return("", nil).Once()
		m.signin.EXPECT().CallbackURL(connections.Method(conn)).Return("").Once()

		resp, err := r.HandlePostConnection(t.Context(), postInput(t))
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.ConnectionOutput)
		require.True(t, ok)
		assert.Empty(t, out.CallbackURL)
		require.NotNil(t, out.LDAP)
		assert.True(t, out.LDAP.HasBindPassword)
		assert.Equal(t, connections.DefaultLDAPFilter, out.LDAP.UserFilter)
		assert.Equal(t, connections.DefaultLDAPEmailAttribute, out.LDAP.EmailAttribute)
	})

	t.Run("a new LDAP identity provider needs its config and password", func(t *testing.T) {
		r, _ := getInstance(t)
		in := postInput(t)
		in.LDAP.BindPassword = ""
		_, err := r.HandlePostConnection(t.Context(), in)
		assert.Contains(t, fields(t, err), "ldap.bind_password")

		in.LDAP = nil
		_, err = r.HandlePostConnection(t.Context(), in)
		assert.NotEmpty(t, fields(t, err))
	})

	t.Run("tests the directory, and looks a user up", func(t *testing.T) {
		r, m := getInstance(t)
		m.connections.EXPECT().TestLDAP(mock.Anything, wsID, conn.ID, "").Return(connections.LDAPEntry{}, nil).Once()
		m.connections.EXPECT().TestLDAP(mock.Anything, wsID, conn.ID, "foo@bar.com").
			Return(connections.LDAPEntry{DN: "CN=Foo", ID: "entryUUID:1", Email: "foo@bar.com"}, nil).Once()

		resp, err := r.HandlePostConnectionTest(t.Context(), testInput(t, ""))
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.ConnectionTestOutput)
		require.True(t, ok)
		assert.True(t, out.OK)
		assert.Nil(t, out.User)

		resp, err = r.HandlePostConnectionTest(t.Context(), testInput(t, "foo@bar.com"))
		require.NoError(t, err)
		out, ok = resp.Response.(workspaces.ConnectionTestOutput)
		require.True(t, ok)
		require.NotNil(t, out.User)
		assert.Equal(t, "CN=Foo", out.User.DN)
	})

	for code, err := range map[string]error{
		"bind":           connections.ErrDirectoryBind,
		"base_dn":        connections.ErrDirectoryBaseDN,
		"user_not_found": connections.ErrDirectoryNoUser,
		"unreachable":    connections.ErrDirectoryUnreachable,
	} {
		t.Run("a failed test tells why: "+code, func(t *testing.T) {
			r, m := getInstance(t)
			m.connections.EXPECT().
				TestLDAP(mock.Anything, wsID, conn.ID, "").
				Return(connections.LDAPEntry{}, err).
				Once()
			resp, errTest := r.HandlePostConnectionTest(t.Context(), testInput(t, ""))
			require.NoError(t, errTest)
			out, ok := resp.Response.(workspaces.ConnectionTestOutput)
			require.True(t, ok)
			assert.False(t, out.OK)
			require.NotNil(t, out.Error)
			assert.Equal(t, code, *out.Error)
		})
	}

	t.Run("outputs that are off, unset or failed stay valid", func(t *testing.T) {
		r, m := getInstance(t)
		off := conn
		off.LDAP = &connections.LDAPConfig{URL: "ldaps://dc1.example.com", BindDN: "CN=svc", BaseDN: "DC=example"}
		m.connections.EXPECT().Create(mock.Anything, wsID, mock.Anything, adminID).Return(off, nil).Once()
		m.connections.EXPECT().Unavailable(mock.Anything, wsID, connections.KindLDAP).
			Return(connections.UnavailablePlan, nil).Once()
		m.signin.EXPECT().CallbackURL(connections.Method(off)).Return("").Once()
		resp, err := r.HandlePostConnection(t.Context(), postInput(t))
		require.NoError(t, err)
		require.NoError(t, rest.Validator.Struct(resp.Response))

		m.connections.EXPECT().TestLDAP(mock.Anything, wsID, conn.ID, "").
			Return(connections.LDAPEntry{}, connections.ErrDirectoryUnreachable).Once()
		resp, err = r.HandlePostConnectionTest(t.Context(), testInput(t, ""))
		require.NoError(t, err)
		require.NoError(t, rest.Validator.Struct(resp.Response))
	})

	t.Run("only LDAP identity providers are tested", func(t *testing.T) {
		r, m := getInstance(t)
		m.connections.EXPECT().TestLDAP(mock.Anything, wsID, conn.ID, "").
			Return(connections.LDAPEntry{}, connections.ErrNotLDAP).Once()
		_, err := r.HandlePostConnectionTest(t.Context(), testInput(t, ""))
		e, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.NotFound, e.Type)
	})
}
