package connections_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/pkg/types"
)

func TestMethod(t *testing.T) {
	id := types.NewIDV7Random()
	method := connections.Method(connections.Connection{ID: id, Kind: connections.KindOIDC})
	assert.Equal(t, "oidc:"+id.String(), method)

	kind, got, ok := connections.ParseMethod(method)
	require.True(t, ok)
	assert.Equal(t, connections.KindOIDC, kind)
	assert.Equal(t, id, got)

	kind, got, ok = connections.ParseMethod("saml:" + id.String())
	require.True(t, ok)
	assert.Equal(t, connections.KindSAML, kind)
	assert.Equal(t, id, got)

	kind, got, ok = connections.ParseMethod("ldap:" + id.String())
	require.True(t, ok)
	assert.Equal(t, connections.KindLDAP, kind)
	assert.Equal(t, id, got)

	for _, m := range []string{"password", "google", "kerberos:" + id.String(), "oidc:nope"} {
		_, _, ok = connections.ParseMethod(m)
		assert.False(t, ok, m)
	}
}

func TestInstance_MethodAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		enabled, inPlan, onInstance, want bool
	}{
		"on and allowed":      {enabled: true, inPlan: true, onInstance: true, want: true},
		"off":                 {enabled: false, inPlan: true, onInstance: true},
		"not in the plan":     {enabled: true, inPlan: false, onInstance: true},
		"off on the instance": {enabled: true, inPlan: true, onInstance: false},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.allow(tc.inPlan, tc.onInstance)
			c := connection(m, tc.enabled)
			expectGet(t, m.read, c)

			ok, err := i.MethodAllowed(t.Context(), m.ws, connections.Method(c))
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
		})
	}

	t.Run("another workspace's connection is not allowed", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectSSOConnection :one").WithArgs(id, m.ws).
			WillReturnRows(pgxmock.NewRows(columns))

		ok, err := i.MethodAllowed(t.Context(), m.ws, "oidc:"+id.String())
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestInstance_PasswordAllowed(t *testing.T) {
	t.Run("its switch on allows it", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.EXPECT().Bool(mock.Anything, m.ws, connections.WorkspacePassword).Return(true, nil).Once()
		ok, err := i.PasswordAllowed(t.Context(), m.ws)
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("off, it is refused while a connection can sign in", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(true, true)
		m.wsSettings.EXPECT().Bool(mock.Anything, m.ws, connections.WorkspacePassword).Return(false, nil).Once()
		m.read.ExpectQuery("-- name: SelectSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, connection(m, true))...))
		ok, err := i.PasswordAllowed(t.Context(), m.ws)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("off, it comes back while no connection can sign in", func(t *testing.T) {
		i, m := getInstance(t)
		m.allow(false, true)
		m.wsSettings.EXPECT().Bool(mock.Anything, m.ws, connections.WorkspacePassword).Return(false, nil).Once()
		m.read.ExpectQuery("-- name: SelectSSOConnections").WithArgs(m.ws).
			WillReturnRows(pgxmock.NewRows(columns).AddRow(row(t, connection(m, true))...))
		ok, err := i.PasswordAllowed(t.Context(), m.ws)
		require.NoError(t, err)
		assert.True(t, ok)
	})
}

func TestInstance_Unavailable(t *testing.T) {
	i, m := getInstance(t)
	m.allow(false, true)
	reason, err := i.Unavailable(t.Context(), m.ws, connections.KindOIDC)
	require.NoError(t, err)
	assert.Equal(t, connections.UnavailablePlan, reason)
}
