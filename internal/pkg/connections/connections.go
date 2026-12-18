package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/pkg/types"
)

// The kinds of connection.
const (
	// KindOIDC is an OpenID Connect identity provider.
	KindOIDC = "oidc"
	// KindSAML is a SAML 2.0 identity provider.
	KindSAML = "saml"
	// KindLDAP is an LDAP directory.
	KindLDAP = "ldap"
)

const (
	// MaxConnections is the most connections a workspace has.
	MaxConnections = 10
	// MaxName is the longest name of a connection.
	MaxName = 64
	// DefaultEmailClaim is the ID token claim holding the email.
	DefaultEmailClaim = "email"
)

var (
	// ErrInvalidConfig is a configuration missing a field or with an
	// invalid one; a *ConfigError tells which.
	ErrInvalidConfig = errors.New("invalid connection configuration")
	// ErrNoSuchConnection is not a connection of the workspace.
	ErrNoSuchConnection = errors.New("no such connection")
	// ErrTooManyConnections is a workspace with [MaxConnections] already.
	ErrTooManyConnections = errors.New("too many connections")
	// ErrNotInPlan is a workspace whose plan does not include the
	// connections ([PlanFeature]).
	ErrNotInPlan = errors.New("not included in the workspace's plan")
	// ErrOffOnInstance is a kind of connection the instance turned off.
	ErrOffOnInstance = errors.New("turned off on this instance")
	// ErrDiscovery is an issuer whose discovery document could not be read.
	ErrDiscovery = errors.New("the issuer's discovery document could not be read")
	// ErrMetadata is SAML metadata that could not be read, or that does not
	// describe an identity provider the server can use.
	ErrMetadata = errors.New("the identity provider's metadata could not be read")
)

// ConfigError is a configuration refused, with the field at fault.
type ConfigError struct {
	Field string
	Err   error
}

func (e *ConfigError) Error() string {
	return e.Field + ": " + e.Err.Error()
}

func (e *ConfigError) Unwrap() error {
	return e.Err
}

// Connection is an identity provider of a workspace.
type Connection struct {
	ID        types.IDV7
	Workspace types.IDV7
	Kind      string
	Name      string
	Enabled   bool
	Created   time.Time
	Updated   time.Time
	// OIDC is the configuration of an OpenID Connect connection.
	OIDC *OIDCConfig
	// SAML is the configuration of a SAML connection.
	SAML *SAMLConfig
	// LDAP is the configuration of an LDAP connection.
	LDAP *LDAPConfig
}

// OIDCConfig is the configuration of an OpenID Connect connection.
type OIDCConfig struct {
	// Issuer is the identity provider's issuer URL: its discovery document
	// is at <Issuer>/.well-known/openid-configuration.
	Issuer       string `json:"issuer"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// EmailClaim is the ID token claim holding the user's email
	// ([DefaultEmailClaim] when empty).
	EmailClaim string `json:"email_claim,omitempty"`
}

// Params creates or changes a connection. On a change, a nil field keeps
// the current value, and an empty OIDC.ClientSecret keeps the current
// secret, as an empty LDAP.BindPassword. OIDC is for an OpenID Connect
// connection, SAML for a SAML one, whose key pair is never changed, LDAP
// for an LDAP one.
type Params struct {
	Kind    string
	Name    *string
	Enabled *bool
	OIDC    *OIDCConfig
	SAML    *SAMLConfig
	LDAP    *LDAPConfig
}

// List returns the connections of a workspace, oldest first.
func (i *Instance) List(ctx context.Context, workspace types.IDV7) ([]Connection, error) {
	rows, err := i.db.Read().GetRepository().SelectSSOConnections(ctx, workspace)
	if err != nil {
		return nil, db.Error(err)
	}
	out := make([]Connection, 0, len(rows))
	for _, row := range rows {
		c, errOpen := i.fromRow(row)
		if errOpen != nil {
			return nil, errOpen
		}
		out = append(out, c)
	}
	return out, nil
}

// Get returns a connection of a workspace.
func (i *Instance) Get(ctx context.Context, workspace, id types.IDV7) (Connection, error) {
	row, err := i.db.Read().GetRepository().SelectSSOConnection(ctx, &repository.SelectSSOConnectionParams{
		ID: id, Workspace: workspace,
	})
	if db.IsErrNotFound(err) {
		return Connection{}, ErrNoSuchConnection
	}
	if err != nil {
		return Connection{}, db.Error(err)
	}
	return i.fromRow(row)
}

// GetByID returns a connection, whatever its workspace.
func (i *Instance) GetByID(ctx context.Context, id types.IDV7) (Connection, error) {
	row, err := i.db.Read().GetRepository().SelectSSOConnectionByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Connection{}, ErrNoSuchConnection
	}
	if err != nil {
		return Connection{}, db.Error(err)
	}
	return i.fromRow(row)
}

// Create adds a connection to a workspace. Turning it on needs the plan
// and the instance to allow its kind. admin is the workspace admin adding
// it. A SAML connection gets its own key pair.
func (i *Instance) Create(ctx context.Context, workspace types.IDV7, p Params, admin types.IDV7) (Connection, error) {
	c := Connection{Workspace: workspace, Kind: p.Kind}
	switch p.Kind {
	case KindOIDC:
		c.OIDC = &OIDCConfig{}
	case KindSAML:
		c.SAML = &SAMLConfig{}
	case KindLDAP:
		c.LDAP = &LDAPConfig{}
	default:
		return Connection{}, &ConfigError{Field: fieldKind, Err: ErrInvalidConfig}
	}
	if err := i.apply(ctx, &c, p); err != nil {
		return Connection{}, err
	}
	if c.SAML != nil {
		var err error
		if c.SAML.SPKey, c.SAML.SPCert, err = newKeyPair(); err != nil {
			return Connection{}, err
		}
	}
	q := i.db.Write().GetRepository()
	count, err := q.CountSSOConnections(ctx, workspace)
	if err != nil {
		return Connection{}, db.Error(err)
	}
	if count >= MaxConnections {
		return Connection{}, ErrTooManyConnections
	}
	config, err := i.seal(c)
	if err != nil {
		return Connection{}, err
	}
	row, err := q.InsertSSOConnection(ctx, &repository.InsertSSOConnectionParams{
		Workspace: workspace, Kind: c.Kind, Name: c.Name, Config: config, Enabled: c.Enabled,
	})
	if err != nil {
		return Connection{}, db.Error(err)
	}
	c.ID, c.Created, c.Updated = row.ID, row.Created, row.Updated
	i.log(ctx, admin, repository.AdminLogActionCreate, c)
	return c, nil
}

// Update changes a connection of a workspace.
func (i *Instance) Update(
	ctx context.Context,
	workspace, id types.IDV7,
	p Params,
	admin types.IDV7,
) (Connection, error) {
	c, err := i.Get(ctx, workspace, id)
	if err != nil {
		return Connection{}, err
	}
	if p.Kind != "" && p.Kind != c.Kind {
		return Connection{}, &ConfigError{Field: fieldKind, Err: ErrInvalidConfig}
	}
	if err = i.apply(ctx, &c, p); err != nil {
		return Connection{}, err
	}
	config, err := i.seal(c)
	if err != nil {
		return Connection{}, err
	}
	row, err := i.db.Write().GetRepository().UpdateSSOConnection(ctx, &repository.UpdateSSOConnectionParams{
		ID: id, Workspace: workspace, Name: c.Name, Config: config, Enabled: c.Enabled,
	})
	if db.IsErrNotFound(err) {
		return Connection{}, ErrNoSuchConnection
	}
	if err != nil {
		return Connection{}, db.Error(err)
	}
	c.Updated = row.Updated
	i.log(ctx, admin, repository.AdminLogActionUpdate, c)
	return c, nil
}

// Delete removes a connection of a workspace, with the identities linked
// at it; the sessions opened with it are refused from their next request.
func (i *Instance) Delete(ctx context.Context, workspace, id, admin types.IDV7) error {
	c, err := i.Get(ctx, workspace, id)
	if err != nil {
		return err
	}
	n, err := i.db.Write().GetRepository().DeleteSSOConnection(ctx, &repository.DeleteSSOConnectionParams{
		ID: id, Workspace: workspace,
	})
	if err != nil {
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchConnection
	}
	i.log(ctx, admin, repository.AdminLogActionDelete, c)
	return nil
}

// apply applies p to c and validates the result. The identity provider
// is checked (an issuer's discovery document, SAML metadata) when it
// changes, or when the connection is turned on.
func (i *Instance) apply(ctx context.Context, c *Connection, p Params) error {
	wasOn, source := c.Enabled, c.source()
	if p.Name != nil {
		c.Name = strings.TrimSpace(*p.Name)
	}
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	if c.Name == "" || len([]rune(c.Name)) > MaxName {
		return &ConfigError{Field: "name", Err: ErrInvalidConfig}
	}
	if err := applyConfig(c, p); err != nil {
		return err
	}
	if c.Enabled && !wasOn {
		if err := i.canTurnOn(ctx, c.Workspace, c.Kind); err != nil {
			return err
		}
	}
	if c.source() != source || c.Enabled && !wasOn {
		return i.check(ctx, *c)
	}
	return nil
}

// applyConfig applies the configuration of p to c, which must be of c's
// kind, and validates it.
func applyConfig(c *Connection, p Params) error {
	if field := foreignConfig(c.Kind, p); field != "" {
		return &ConfigError{Field: field, Err: ErrInvalidConfig}
	}
	switch {
	case c.OIDC != nil:
		if p.OIDC != nil {
			applyOIDC(c.OIDC, *p.OIDC)
		}
		return validateOIDC(*c.OIDC)
	case c.SAML != nil:
		if p.SAML != nil {
			applySAML(c.SAML, *p.SAML)
		}
		return validateSAML(*c.SAML)
	default:
		if p.LDAP != nil {
			applyLDAP(c.LDAP, *p.LDAP)
		}
		return validateLDAP(*c.LDAP)
	}
}

// foreignConfig is the configuration of p that is not of kind, if any.
func foreignConfig(kind string, p Params) string {
	switch {
	case p.OIDC != nil && kind != KindOIDC:
		return KindOIDC
	case p.SAML != nil && kind != KindSAML:
		return KindSAML
	case p.LDAP != nil && kind != KindLDAP:
		return KindLDAP
	}
	return ""
}

// check checks a connection's identity provider: an OpenID Connect
// issuer's discovery document, SAML metadata, or an LDAP directory.
func (i *Instance) check(ctx context.Context, c Connection) error {
	switch {
	case c.OIDC != nil:
		if err := i.discoverer.Discover(ctx, c.OIDC.Issuer); err != nil {
			i.logger.Info("failed to discover an issuer", zap.String("issuer", c.OIDC.Issuer), zap.Error(err))
			return &ConfigError{Field: "oidc.issuer", Err: ErrDiscovery}
		}
		return nil
	case c.SAML != nil:
		return i.checkSAML(ctx, *c.SAML)
	default:
		return i.checkLDAP(ctx, *c.LDAP)
	}
}

// checkSAML reads SAML metadata.
func (i *Instance) checkSAML(ctx context.Context, cfg SAMLConfig) error {
	data, field := []byte(cfg.MetadataXML), "saml.metadata_xml"
	if cfg.MetadataURL != "" {
		field = "saml.metadata_url"
		var err error
		if data, err = i.discoverer.SAMLMetadata(ctx, cfg.MetadataURL); err != nil {
			i.logger.Info("failed to fetch SAML metadata", zap.String("url", cfg.MetadataURL), zap.Error(err))
			return &ConfigError{Field: field, Err: ErrMetadata}
		}
	}
	if _, err := ParseSAMLMetadata(data); err != nil {
		i.logger.Info("failed to read SAML metadata", zap.Error(err))
		return &ConfigError{Field: field, Err: ErrMetadata}
	}
	return nil
}

// checkLDAP reaches an LDAP directory with the service account, and reads
// its base DN; a failure names the field at fault.
func (i *Instance) checkLDAP(ctx context.Context, cfg LDAPConfig) error {
	err := i.directory.Check(ctx, cfg)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrDirectoryBind):
		return &ConfigError{Field: "ldap.bind_dn", Err: err}
	case errors.Is(err, ErrDirectoryBaseDN):
		return &ConfigError{Field: "ldap.base_dn", Err: err}
	}
	i.logger.Info("failed to reach a directory", zap.String("url", cfg.URL), zap.Error(err))
	return &ConfigError{Field: "ldap.url", Err: ErrDirectoryUnreachable}
}

// source is where a connection's identity provider is described: an
// issuer, SAML metadata, or a directory and its service account.
func (c Connection) source() string {
	switch {
	case c.OIDC != nil:
		return c.OIDC.Issuer
	case c.SAML != nil:
		return c.SAML.MetadataURL + "\n" + c.SAML.MetadataXML
	case c.LDAP != nil:
		return strings.Join([]string{
			c.LDAP.URL, strconv.FormatBool(c.LDAP.StartTLS), c.LDAP.CACert, c.LDAP.BindDN, c.LDAP.BindPassword,
			c.LDAP.BaseDN,
		}, "\n")
	}
	return ""
}

// canTurnOn refuses turning on a connection the plan or the instance does
// not allow.
func (i *Instance) canTurnOn(ctx context.Context, workspace types.IDV7, kind string) error {
	reason, err := i.unavailable(ctx, workspace, kind)
	if err != nil {
		return err
	}
	switch reason {
	case UnavailablePlan:
		return ErrNotInPlan
	case UnavailableInstance:
		return ErrOffOnInstance
	}
	return nil
}

// applyOIDC applies a change to an OpenID Connect configuration: an empty
// secret keeps the current one.
func applyOIDC(cfg *OIDCConfig, p OIDCConfig) {
	// Kept as typed: the discovery document must name the same issuer,
	// trailing slash included (Auth0).
	cfg.Issuer = strings.TrimSpace(p.Issuer)
	cfg.ClientID = strings.TrimSpace(p.ClientID)
	if p.ClientSecret != "" {
		cfg.ClientSecret = p.ClientSecret
	}
	cfg.EmailClaim = strings.TrimSpace(p.EmailClaim)
	if cfg.EmailClaim == DefaultEmailClaim {
		cfg.EmailClaim = ""
	}
}

// claimName is a claim name: letters, digits and a few separators.
var claimName = regexp.MustCompile(`^[A-Za-z0-9_.:/-]{1,128}$`)

// validateOIDC checks an OpenID Connect configuration. The issuer is a
// [providerURL].
func validateOIDC(cfg OIDCConfig) error {
	if !providerURL(cfg.Issuer, false) {
		return &ConfigError{Field: "oidc.issuer", Err: ErrInvalidConfig}
	}
	if cfg.ClientID == "" || len(cfg.ClientID) > 512 {
		return &ConfigError{Field: "oidc.client_id", Err: ErrInvalidConfig}
	}
	if cfg.ClientSecret == "" || len(cfg.ClientSecret) > 2048 {
		return &ConfigError{Field: "oidc.client_secret", Err: ErrInvalidConfig}
	}
	if cfg.EmailClaim != "" && !claimName.MatchString(cfg.EmailClaim) {
		return &ConfigError{Field: "oidc.email_claim", Err: ErrInvalidConfig}
	}
	return nil
}

// providerURL tells whether raw is an identity provider's URL: HTTPS,
// without fragment or credentials, and without query unless query; plain
// HTTP only on a loopback address, for tests and development.
func providerURL(raw string, query bool) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (query || u.RawQuery == "") && u.Fragment == "" && u.User == nil &&
		(u.Scheme == "https" || u.Scheme == "http" && loopback(u.Hostname()))
}

// loopback tells whether a host is localhost or a loopback address.
func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// fieldKind is the field, and the admin log key, of a connection's kind.
const fieldKind = "kind"

// seal encrypts the configuration of a connection.
func (i *Instance) seal(c Connection) (string, error) {
	var config any = c.OIDC
	switch {
	case c.SAML != nil:
		config = c.SAML
	case c.LDAP != nil:
		config = c.LDAP
	}
	plain, err := json.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("failed to encode the configuration: %w", err)
	}
	return sealed.Seal(i.key, plain)
}

// fromRow is the Connection of a row, its configuration decrypted.
func (i *Instance) fromRow(row *repository.WorkspaceSsoConnection) (Connection, error) {
	c := Connection{
		ID: row.ID, Workspace: row.Workspace, Kind: row.Kind, Name: row.Name, Enabled: row.Enabled,
		Created: row.Created, Updated: row.Updated,
	}
	var config any
	switch row.Kind {
	case KindSAML:
		c.SAML = &SAMLConfig{}
		config = c.SAML
	case KindLDAP:
		c.LDAP = &LDAPConfig{}
		config = c.LDAP
	default:
		c.OIDC = &OIDCConfig{}
		config = c.OIDC
	}
	plain, err := sealed.Open(i.key, row.Config)
	if err != nil {
		return Connection{}, fmt.Errorf("failed to decrypt the configuration of connection %s: %w", row.ID, err)
	}
	if err = json.Unmarshal(plain, config); err != nil {
		return Connection{}, fmt.Errorf("failed to decode the configuration of connection %s: %w", row.ID, err)
	}
	return c, nil
}

// log records a change of a connection in the admin log, never its
// secrets. A failure is only logged.
func (i *Instance) log(ctx context.Context, admin types.IDV7, action repository.AdminLogAction, c Connection) {
	metadata := map[string]string{
		"workspace": c.Workspace.String(),
		fieldKind:   c.Kind,
		"name":      c.Name,
		"enabled":   strconv.FormatBool(c.Enabled),
	}
	if c.OIDC != nil {
		metadata["issuer"] = c.OIDC.Issuer
		metadata["client_id"] = c.OIDC.ClientID
	}
	if c.SAML != nil {
		metadata["metadata_url"] = c.SAML.MetadataURL
	}
	if c.LDAP != nil {
		metadata["url"] = c.LDAP.URL
		metadata["bind_dn"] = c.LDAP.BindDN
		metadata["base_dn"] = c.LDAP.BaseDN
	}
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &admin,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceSsoConnection,
		SubjectID:   c.ID.String(),
		Metadata:    metadata,
	}); err != nil {
		i.logger.Warn("failed to record a connection change in the admin log", zap.Error(err))
	}
}
