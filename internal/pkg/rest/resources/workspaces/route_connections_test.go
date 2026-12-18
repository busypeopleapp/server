package workspaces_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Connections(t *testing.T) {
	wsID, adminID := types.NewIDV7Random(), types.NewIDV7Random()
	conn := connections.Connection{
		ID:        types.NewIDV7Random(),
		Workspace: wsID,
		Kind:      connections.KindOIDC,
		Name:      "Acme SSO",
		Created:   time.Now(),
		Updated:   time.Now(),
		OIDC:      &connections.OIDCConfig{Issuer: "https://sso.example.com", ClientID: "cid", ClientSecret: "secret"},
	}
	method := connections.Method(conn)
	callbackURL := "https://api.example.com/auth/sso/" + conn.ID.String() + "/callback"
	restErr := func(t *testing.T, err error) *resterrors.Error {
		t.Helper()
		e, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok, err)
		return e
	}
	postInput := func(t *testing.T) workspaces.PostConnectionInput {
		var in workspaces.PostConnectionInput
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, adminID)
		in.Kind, in.Name = connections.KindOIDC, "Acme SSO"
		in.OIDC = &workspaces.ConnectionOIDCInput{
			Issuer:       "https://sso.example.com",
			ClientID:     "cid",
			ClientSecret: "secret",
		}
		return in
	}

	t.Run("lists the identity providers without their secrets", func(t *testing.T) {
		r, m := getInstance(t)
		var in workspaces.GetConnectionsInput
		in.WorkspaceID = wsID
		m.connections.EXPECT().List(mock.Anything, wsID).Return([]connections.Connection{conn}, nil).Once()
		m.connections.EXPECT().Unavailable(mock.Anything, wsID, connections.KindOIDC).
			Return(connections.UnavailablePlan, nil).Once()
		m.signin.EXPECT().CallbackURL(method).Return(callbackURL).Once()

		resp, err := r.HandleGetConnections(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.ConnectionsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		c := out.List[0]
		assert.Equal(t, callbackURL, c.CallbackURL)
		assert.False(t, c.Available)
		require.NotNil(t, c.UnavailableReason)
		assert.Equal(t, connections.UnavailablePlan, *c.UnavailableReason)
		require.NotNil(t, c.OIDC)
		assert.True(t, c.OIDC.HasClientSecret)
		assert.Equal(t, connections.DefaultEmailClaim, c.OIDC.EmailClaim)
	})

	t.Run("adds an identity provider", func(t *testing.T) {
		r, m := getInstance(t)
		m.connections.EXPECT().Create(mock.Anything, wsID, mock.MatchedBy(func(p connections.Params) bool {
			return p.Kind == connections.KindOIDC && *p.Name == "Acme SSO" && p.OIDC.ClientSecret == "secret"
		}), adminID).Return(conn, nil).Once()
		m.connections.EXPECT().Unavailable(mock.Anything, wsID, connections.KindOIDC).Return("", nil).Once()
		m.signin.EXPECT().CallbackURL(method).Return(callbackURL).Once()

		resp, err := r.HandlePostConnection(t.Context(), postInput(t))
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(workspaces.ConnectionOutput)
		require.True(t, ok)
		assert.True(t, out.Available)
		assert.Nil(t, out.UnavailableReason)
	})

	t.Run("a new identity provider needs its secret", func(t *testing.T) {
		r, _ := getInstance(t)
		in := postInput(t)
		in.OIDC.ClientSecret = ""

		_, err := r.HandlePostConnection(t.Context(), in)
		assert.Contains(t, restErr(t, err).Fields, "oidc.client_secret")
	})

	for name, tc := range map[string]struct {
		err   error
		typ   resterrors.ErrorType
		field string
	}{
		"an issuer that cannot be discovered": {
			err: &connections.ConfigError{Field: "oidc.issuer", Err: connections.ErrDiscovery},
			typ: resterrors.InvalidRequest, field: "oidc.issuer",
		},
		"SAML metadata that cannot be read": {
			err: &connections.ConfigError{Field: "saml.metadata_url", Err: connections.ErrMetadata},
			typ: resterrors.InvalidRequest, field: "saml.metadata_url",
		},
		"an invalid field": {
			err: &connections.ConfigError{Field: "oidc.client_id", Err: connections.ErrInvalidConfig},
			typ: resterrors.InvalidRequest, field: "oidc.client_id",
		},
		"not in the plan":       {err: connections.ErrNotInPlan, typ: resterrors.PlanLimit},
		"off on the instance":   {err: connections.ErrOffOnInstance, typ: resterrors.Forbidden},
		"too many":              {err: connections.ErrTooManyConnections, typ: resterrors.InvalidRequest, field: "name"},
		"an unknown connection": {err: connections.ErrNoSuchConnection, typ: resterrors.NotFound},
	} {
		t.Run("a change refused: "+name, func(t *testing.T) {
			r, m := getInstance(t)
			var in workspaces.PatchConnectionInput
			in.WorkspaceID, in.ConnectionID = wsID, conn.ID
			in.User = testhelpers.GetTestUser(t, adminID)
			in.Enabled = new(true)
			m.connections.EXPECT().
				Update(mock.Anything, wsID, conn.ID, connections.Params{Enabled: in.Enabled}, adminID).
				Return(connections.Connection{}, tc.err).
				Once()

			_, err := r.HandlePatchConnection(t.Context(), in)
			e := restErr(t, err)
			assert.Equal(t, tc.typ, e.Type)
			if tc.field != "" {
				assert.Contains(t, e.Fields, tc.field)
			}
		})
	}

	t.Run("adds a SAML identity provider, with what to register at it", func(t *testing.T) {
		r, m := getInstance(t)
		samlConn := conn
		samlConn.Kind, samlConn.OIDC = connections.KindSAML, nil
		samlConn.SAML = &connections.SAMLConfig{MetadataURL: "https://idp.example.com/md", SPKey: "k", SPCert: "c"}
		samlMethod := connections.Method(samlConn)
		base := "https://api.example.com/auth/saml/" + conn.ID.String()
		m.connections.EXPECT().Create(mock.Anything, wsID, mock.MatchedBy(func(p connections.Params) bool {
			return p.Kind == connections.KindSAML && p.OIDC == nil && p.SAML.MetadataURL == "https://idp.example.com/md"
		}), adminID).Return(samlConn, nil).Once()
		m.connections.EXPECT().Unavailable(mock.Anything, wsID, connections.KindSAML).Return("", nil).Once()
		m.signin.EXPECT().CallbackURL(samlMethod).Return(base + "/acs").Once()
		m.signin.EXPECT().SAMLMetadataURL(samlMethod).Return(base + "/metadata").Times(2)

		in := postInput(t)
		in.Kind, in.OIDC = connections.KindSAML, nil
		in.SAML = &workspaces.ConnectionSAMLInput{MetadataURL: "https://idp.example.com/md"}
		resp, err := r.HandlePostConnection(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.ConnectionOutput)
		require.True(t, ok)
		assert.Equal(t, base+"/acs", out.CallbackURL)
		assert.Nil(t, out.OIDC)
		require.NotNil(t, out.SAML)
		assert.Equal(t, base+"/metadata", out.SAML.EntityID)
		assert.Equal(t, base+"/metadata", out.SAML.SPMetadataURL)
		require.NotNil(t, out.SAML.MetadataURL)
		assert.Equal(t, "https://idp.example.com/md", *out.SAML.MetadataURL)
		assert.False(t, out.SAML.HasMetadataXML)
		assert.Nil(t, out.SAML.EmailAttribute)
	})

	for name, tc := range map[string]struct {
		kind  string
		oidc  bool
		saml  bool
		field string
	}{
		"SAML without its metadata":          {kind: connections.KindSAML, field: "saml.metadata_url"},
		"SAML with an OpenID Connect config": {kind: connections.KindSAML, oidc: true, saml: true, field: "oidc"},
		"OpenID Connect with a SAML config":  {kind: connections.KindOIDC, oidc: true, saml: true, field: "saml"},
		"OpenID Connect without its config":  {kind: connections.KindOIDC, field: "oidc.client_secret"},
	} {
		t.Run("a new identity provider is refused: "+name, func(t *testing.T) {
			r, _ := getInstance(t)
			in := postInput(t)
			in.Kind = tc.kind
			if !tc.oidc {
				in.OIDC = nil
			}
			if tc.saml {
				in.SAML = &workspaces.ConnectionSAMLInput{MetadataURL: "https://idp.example.com/md"}
			}
			_, err := r.HandlePostConnection(t.Context(), in)
			assert.Contains(t, restErr(t, err).Fields, tc.field)
		})
	}

	t.Run("removes an identity provider", func(t *testing.T) {
		r, m := getInstance(t)
		var in workspaces.ConnectionInput
		in.WorkspaceID, in.ConnectionID = wsID, conn.ID
		in.User = testhelpers.GetTestUser(t, adminID)
		m.connections.EXPECT().Delete(mock.Anything, wsID, conn.ID, adminID).Return(nil).Once()

		_, err := r.HandleDeleteConnection(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("an unknown identity provider is not found", func(t *testing.T) {
		r, m := getInstance(t)
		var in workspaces.ConnectionInput
		in.WorkspaceID, in.ConnectionID = wsID, conn.ID
		in.User = testhelpers.GetTestUser(t, adminID)
		m.connections.EXPECT().
			Delete(mock.Anything, wsID, conn.ID, adminID).
			Return(connections.ErrNoSuchConnection).
			Once()

		_, err := r.HandleDeleteConnection(t.Context(), in)
		assert.Equal(t, resterrors.NotFound, restErr(t, err).Type)
	})
}
