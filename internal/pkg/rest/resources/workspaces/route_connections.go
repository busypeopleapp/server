package workspaces

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetConnections lists the identity providers of the workspace.
func (r *Resources) HandleGetConnections(ctx context.Context, in GetConnectionsInput) (route.Response, error) {
	list, err := r.connections.List(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the identity providers: %w", err)
	}
	out := ConnectionsOutput{List: make([]ConnectionOutput, 0, len(list))}
	for _, c := range list {
		o, errOut := r.connectionOutput(ctx, c)
		if errOut != nil {
			return route.Response{}, errOut
		}
		out.List = append(out.List, o)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostConnection adds an identity provider to the workspace.
func (r *Resources) HandlePostConnection(ctx context.Context, in PostConnectionInput) (route.Response, error) {
	if err := checkConnectionKind(ctx, in); err != nil {
		return route.Response{}, err
	}
	c, err := r.connections.Create(ctx, in.WorkspaceID, connections.Params{
		Kind: in.Kind, Name: &in.Name, Enabled: &in.Enabled,
		OIDC: oidcParams(in.OIDC), SAML: samlParams(in.SAML), LDAP: ldapParams(in.LDAP),
	}, in.User.ID())
	if err != nil {
		return route.Response{}, connectionError(ctx, err)
	}
	out, err := r.connectionOutput(ctx, c)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// HandlePatchConnection changes an identity provider of the workspace.
func (r *Resources) HandlePatchConnection(ctx context.Context, in PatchConnectionInput) (route.Response, error) {
	c, err := r.connections.Update(ctx, in.WorkspaceID, in.ConnectionID, connections.Params{
		Name: in.Name, Enabled: in.Enabled,
		OIDC: oidcParams(in.OIDC), SAML: samlParams(in.SAML), LDAP: ldapParams(in.LDAP),
	}, in.User.ID())
	if err != nil {
		return route.Response{}, connectionError(ctx, err)
	}
	out, err := r.connectionOutput(ctx, c)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleDeleteConnection removes an identity provider of the workspace.
func (r *Resources) HandleDeleteConnection(ctx context.Context, in ConnectionInput) (http.Header, error) {
	err := r.connections.Delete(ctx, in.WorkspaceID, in.ConnectionID, in.User.ID())
	if errors.Is(err, connections.ErrNoSuchConnection) {
		return nil, resterrors.NewNotFound()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to remove the identity provider: %w", err)
	}
	return nil, nil
}

// HandlePostConnectionTest tests an LDAP identity provider of the
// workspace: the directory must answer the service account, and find the
// user of email when given. It changes nothing; a failure is an outcome,
// not an error.
func (r *Resources) HandlePostConnectionTest(ctx context.Context, in PostConnectionTestInput) (route.Response, error) {
	entry, err := r.connections.TestLDAP(ctx, in.WorkspaceID, in.ConnectionID, in.Email)
	out := ConnectionTestOutput{OK: err == nil}
	switch {
	case errors.Is(err, connections.ErrNoSuchConnection), errors.Is(err, connections.ErrNotLDAP):
		return route.Response{}, resterrors.NewNotFound()
	case errors.Is(err, connections.ErrDirectoryBind):
		out.Error = new("bind")
	case errors.Is(err, connections.ErrDirectoryBaseDN):
		out.Error = new("base_dn")
	case errors.Is(err, connections.ErrDirectoryNoUser):
		out.Error = new("user_not_found")
	case errors.Is(err, connections.ErrDirectoryUnreachable):
		out.Error = new("unreachable")
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to test the identity provider: %w", err)
	case in.Email != "":
		out.User = &ConnectionTestUserOutput{DN: entry.DN, ID: entry.ID, Email: entry.Email}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterConnectionRoutes registers the routes of the workspace's
// identity providers, before GET /{id}, which would take GET /connections.
func (r *Resources) RegisterConnectionRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/connections",
		r.HandleGetConnections,
		route.WithResponse(
			http.StatusOK,
			&ConnectionsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The identity providers of the workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists the workspace's identity providers")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the workspace's own identity providers (single sign-on), oldest first, without their secrets. Members sign in with one that is on and available; it signs in only the emails of the domains the workspace verified",
		)),
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/connections",
		r.HandlePostConnection,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusCreated,
			&ConnectionOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The identity provider"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewPlanLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Turning it on while the workspace's plan does not include single sign-on (PlanLimit), or while the instance turned it off (Forbidden)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Adds an identity provider to the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds an identity provider. OpenID Connect: register callback_url at the provider as its redirect URL; its issuer's discovery document is read when it changes or when it is turned on. SAML: give the provider's metadata (a URL or the XML), and register at the provider saml.sp_metadata_url, or saml.entity_id and callback_url (the ACS URL); the metadata is read when it changes or when it is turned on. LDAP: give the directory (reachable from the server over TLS) and its service account, which are checked when they change or when it is turned on; members then sign in with their directory password on the sign-in form, and POST /workspaces/connections/{connection_id}/test proves it works. Then turn it on. At most 10",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/connections/{connection_id}",
		r.HandlePatchConnection,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&ConnectionOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The identity provider"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewPlanLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Turning it on while the workspace's plan does not include single sign-on (PlanLimit), or while the instance turned it off (Forbidden)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Changes an identity provider of the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes the name, the switch or the configuration of an identity provider. Turning it off ends the sessions opened with it at their next request",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/connections/{connection_id}/test",
		r.HandlePostConnectionTest,
		route.WithDecodeBody(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&ConnectionTestOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The outcome of the test"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Tests an LDAP identity provider of the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Proves that the server reaches the LDAP directory over TLS with the service account and finds its base DN, and, with email, finds the user of that email (no password is checked). It changes nothing, whether the identity provider is on or not. Another kind of identity provider is not found",
		)),
	)
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/connections/{connection_id}",
		r.HandleDeleteConnection,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The identity provider is removed"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Removes an identity provider of the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Removes an identity provider and the identities linked at it; the sessions opened with it end at their next request",
		)),
	)
}

// connectionOutput is the output of a connection, with whether it is
// available.
func (r *Resources) connectionOutput(ctx context.Context, c connections.Connection) (ConnectionOutput, error) {
	reason, err := r.connections.Unavailable(ctx, c.Workspace, c.Kind)
	if err != nil {
		return ConnectionOutput{}, fmt.Errorf("failed to read whether the identity provider is available: %w", err)
	}
	out := ConnectionOutput{
		ID:          c.ID,
		Kind:        c.Kind,
		Name:        c.Name,
		Enabled:     c.Enabled,
		Available:   reason == "",
		CallbackURL: r.signin.CallbackURL(connections.Method(c)),
		Created:     c.Created,
		Updated:     c.Updated,
	}
	if reason != "" {
		out.UnavailableReason = &reason
	}
	if c.LDAP != nil {
		out.LDAP = ldapOutput(*c.LDAP)
	}
	if c.SAML != nil {
		method := connections.Method(c)
		out.SAML = &ConnectionSAMLOutput{
			MetadataURL:    nonEmpty(c.SAML.MetadataURL),
			HasMetadataXML: c.SAML.MetadataXML != "",
			EmailAttribute: nonEmpty(c.SAML.EmailAttribute),
			EntityID:       r.signin.SAMLMetadataURL(method),
			SPMetadataURL:  r.signin.SAMLMetadataURL(method),
		}
	}
	if c.OIDC != nil {
		claim := c.OIDC.EmailClaim
		if claim == "" {
			claim = connections.DefaultEmailClaim
		}
		out.OIDC = &ConnectionOIDCOutput{
			Issuer:          c.OIDC.Issuer,
			ClientID:        c.OIDC.ClientID,
			HasClientSecret: c.OIDC.ClientSecret != "",
			EmailClaim:      claim,
		}
	}
	return out, nil
}

// oidcParams is the OpenID Connect configuration of an input.
func oidcParams(in *ConnectionOIDCInput) *connections.OIDCConfig {
	if in == nil {
		return nil
	}
	return &connections.OIDCConfig{
		Issuer: in.Issuer, ClientID: in.ClientID, ClientSecret: in.ClientSecret, EmailClaim: in.EmailClaim,
	}
}

// ldapParams is the LDAP configuration of an input.
func ldapParams(in *ConnectionLDAPInput) *connections.LDAPConfig {
	if in == nil {
		return nil
	}
	return &connections.LDAPConfig{
		URL: in.URL, StartTLS: in.StartTLS, CACert: in.CACert, BindDN: in.BindDN, BindPassword: in.BindPassword,
		BaseDN: in.BaseDN, UserFilter: in.UserFilter, EmailAttribute: in.EmailAttribute,
	}
}

// ldapOutput is the output of an LDAP configuration, without its secret.
func ldapOutput(cfg connections.LDAPConfig) *ConnectionLDAPOutput {
	return &ConnectionLDAPOutput{
		URL:             cfg.URL,
		StartTLS:        cfg.StartTLS,
		HasCACert:       cfg.CACert != "",
		BindDN:          cfg.BindDN,
		HasBindPassword: cfg.BindPassword != "",
		BaseDN:          cfg.BaseDN,
		UserFilter:      cmp.Or(cfg.UserFilter, connections.DefaultLDAPFilter),
		EmailAttribute:  cmp.Or(cfg.EmailAttribute, connections.DefaultLDAPEmailAttribute),
	}
}

// samlParams is the SAML configuration of an input.
func samlParams(in *ConnectionSAMLInput) *connections.SAMLConfig {
	if in == nil {
		return nil
	}
	return &connections.SAMLConfig{
		MetadataURL: in.MetadataURL, MetadataXML: in.MetadataXML, EmailAttribute: in.EmailAttribute,
	}
}

// nonEmpty is s, nil when empty.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// checkConnectionKind refuses a new identity provider without the
// configuration of its kind, or with another kind's: an OpenID Connect one
// needs its client secret.
func checkConnectionKind(ctx context.Context, in PostConnectionInput) error {
	loc := locale.Get(ctx)
	restErr := resterrors.NewInvalidRequest()
	switch {
	case in.OIDC != nil && in.Kind != connections.KindOIDC:
		restErr.FieldError(connections.KindOIDC, loc.Get("invalid value"))
	case in.SAML != nil && in.Kind != connections.KindSAML:
		restErr.FieldError(connections.KindSAML, loc.Get("invalid value"))
	case in.LDAP != nil && in.Kind != connections.KindLDAP:
		restErr.FieldError(connections.KindLDAP, loc.Get("invalid value"))
	case in.Kind == connections.KindOIDC && (in.OIDC == nil || in.OIDC.ClientSecret == ""):
		restErr.FieldError("oidc.client_secret", loc.Get("a client secret is required"))
	case in.Kind == connections.KindSAML && in.SAML == nil:
		restErr.FieldError("saml.metadata_url", loc.Get("the identity provider's metadata is required"))
	case in.Kind == connections.KindLDAP && (in.LDAP == nil || in.LDAP.BindPassword == ""):
		restErr.FieldError("ldap.bind_password", loc.Get("the service account's password is required"))
	default:
		return nil
	}
	return restErr
}

// connectionError is the REST error of a connection's change.
func connectionError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	if configErr, ok := errors.AsType[*connections.ConfigError](err); ok {
		restErr := resterrors.NewInvalidRequest()
		switch {
		case errors.Is(err, connections.ErrDiscovery):
			restErr.FieldError(configErr.Field, loc.Get("the issuer's discovery document could not be read"))
		case errors.Is(err, connections.ErrMetadata):
			restErr.FieldError(configErr.Field, loc.Get("the identity provider's metadata could not be read"))
		case errors.Is(err, connections.ErrDirectoryUnreachable):
			restErr.FieldError(configErr.Field, loc.Get("the directory could not be reached over TLS"))
		case errors.Is(err, connections.ErrDirectoryBind):
			restErr.FieldError(configErr.Field, loc.Get("the directory refused the service account"))
		case errors.Is(err, connections.ErrDirectoryBaseDN):
			restErr.FieldError(configErr.Field, loc.Get("the directory has no such base DN"))
		default:
			restErr.FieldError(configErr.Field, loc.Get("invalid value"))
		}
		return restErr
	}
	switch {
	case errors.Is(err, connections.ErrNoSuchConnection):
		return resterrors.NewNotFound()
	case errors.Is(err, connections.ErrNotInPlan):
		return resterrors.NewPlanLimit(loc.Get("single sign-on is not in the workspace's plan"))
	case errors.Is(err, connections.ErrOffOnInstance):
		return resterrors.NewForbidden(loc.Get("this kind of identity provider is turned off on this instance"))
	case errors.Is(err, connections.ErrTooManyConnections):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("name", loc.Get("the workspace has too many identity providers"))
		return restErr
	}
	return fmt.Errorf("failed to save the identity provider: %w", err)
}
