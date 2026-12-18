package connections

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

const (
	// DefaultLDAPFilter finds a user by email, `{email}` replaced by the
	// escaped email.
	DefaultLDAPFilter = "(mail={email})"
	// DefaultLDAPEmailAttribute is the attribute holding a user's email.
	DefaultLDAPEmailAttribute = "mail"
	// ldapTimeout bounds connecting to a directory, and each request.
	ldapTimeout = 10 * time.Second
	// emailPlaceholder is replaced by the email in a user filter.
	emailPlaceholder = "{email}"
)

var (
	// ErrDirectoryUnreachable is a directory that could not be reached
	// over TLS.
	ErrDirectoryUnreachable = errors.New("the directory could not be reached")
	// ErrDirectoryBind is a service account the directory refused.
	ErrDirectoryBind = errors.New("the directory refused the service account")
	// ErrDirectoryBaseDN is a base DN the directory does not have.
	ErrDirectoryBaseDN = errors.New("the directory has no such base DN")
	// ErrDirectoryNoUser is an email that matches no user of the directory,
	// or several.
	ErrDirectoryNoUser = errors.New("no user of the directory has this email")
	// ErrDirectoryBadPassword is a password the directory refused.
	ErrDirectoryBadPassword = errors.New("the directory refused the password")
	// ErrNotLDAP is a connection that is not an LDAP one.
	ErrNotLDAP = errors.New("not an LDAP connection")
)

// LDAPConfig is the configuration of an LDAP connection. The directory is
// reached over TLS only: ldaps://, or ldap:// with StartTLS. A service
// account finds the user by email, then the server binds as the user with
// their password, which it never keeps.
type LDAPConfig struct {
	URL      string `json:"url"`
	StartTLS bool   `json:"start_tls,omitempty"`
	// CACert is the PEM certificate of a private certificate authority
	// that signed the directory's certificate; the system's otherwise.
	CACert       string `json:"ca_cert,omitempty"`
	BindDN       string `json:"bind_dn"`
	BindPassword string `json:"bind_password"`
	BaseDN       string `json:"base_dn"`
	// UserFilter finds a user, `{email}` replaced by the escaped email
	// ([DefaultLDAPFilter] when empty).
	UserFilter string `json:"user_filter,omitempty"`
	// EmailAttribute holds a user's email ([DefaultLDAPEmailAttribute]
	// when empty).
	EmailAttribute string `json:"email_attribute,omitempty"`
}

// LDAPEntry is a user of a directory.
type LDAPEntry struct {
	DN string
	// ID is the user's stable identifier: objectGUID (Active Directory),
	// entryUUID (OpenLDAP), nsUniqueId or ipaUniqueID, else the DN.
	ID    string
	Email string
}

// LDAPDialer opens a connection to a directory; ldaps:// URLs with
// tlsConfig.
type LDAPDialer func(ctx context.Context, url string, tlsConfig *tls.Config) (LDAPConn, error)

// LDAPDirectory talks to the LDAP directories.
type LDAPDirectory struct {
	dial LDAPDialer
}

// NewLDAPDirectory talks to the directories through dial; nil dials them
// over the network.
func NewLDAPDirectory(dial LDAPDialer) LDAPDirectory {
	if dial == nil {
		dial = dialLDAP
	}
	return LDAPDirectory{dial: dial}
}

// Check reaches a directory with the service account, and reads its base
// DN.
func (d LDAPDirectory) Check(ctx context.Context, cfg LDAPConfig) error {
	conn, err := d.connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.Search(ldap.NewSearchRequest(cfg.BaseDN, ldap.ScopeBaseObject, ldap.NeverDerefAliases,
		1, int(ldapTimeout.Seconds()), false, "(objectClass=*)", []string{"dn"}, nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return ErrDirectoryBaseDN
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDirectoryUnreachable, err)
	}
	return nil
}

// Find finds the user of an email with the service account.
func (d LDAPDirectory) Find(ctx context.Context, cfg LDAPConfig, email string) (LDAPEntry, error) {
	conn, err := d.connect(ctx, cfg)
	if err != nil {
		return LDAPEntry{}, err
	}
	defer func() { _ = conn.Close() }()
	return findUser(conn, cfg, email)
}

// Authenticate finds the user of an email with the service account, then
// binds as the user with password. An empty password is refused: the
// directory would take it as an anonymous bind.
func (d LDAPDirectory) Authenticate(ctx context.Context, cfg LDAPConfig, email, password string) (LDAPEntry, error) {
	if password == "" {
		return LDAPEntry{}, ErrDirectoryBadPassword
	}
	conn, err := d.connect(ctx, cfg)
	if err != nil {
		return LDAPEntry{}, err
	}
	defer func() { _ = conn.Close() }()
	entry, err := findUser(conn, cfg, email)
	if err != nil {
		return LDAPEntry{}, err
	}
	err = conn.Bind(entry.DN, password)
	if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
		return LDAPEntry{}, ErrDirectoryBadPassword
	}
	if err != nil {
		return LDAPEntry{}, fmt.Errorf("%w: %w", ErrDirectoryUnreachable, err)
	}
	return entry, nil
}

// connect opens a TLS connection to a directory, bound as the service
// account.
func (d LDAPDirectory) connect(ctx context.Context, cfg LDAPConfig) (LDAPConn, error) {
	tlsConfig, err := ldapTLSConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDirectoryUnreachable, err)
	}
	conn, err := d.dial(ctx, cfg.URL, tlsConfig)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDirectoryUnreachable, err)
	}
	if cfg.StartTLS {
		if err = conn.StartTLS(tlsConfig); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("%w: StartTLS: %w", ErrDirectoryUnreachable, err)
		}
	}
	err = conn.Bind(cfg.BindDN, cfg.BindPassword)
	if err != nil {
		_ = conn.Close()
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, ErrDirectoryBind
		}
		return nil, fmt.Errorf("%w: %w", ErrDirectoryUnreachable, err)
	}
	return conn, nil
}

// ldapIDAttributes are the attributes holding a user's stable identifier,
// in the order they are looked for.
var ldapIDAttributes = []string{"objectGUID", "entryUUID", "nsUniqueId", "ipaUniqueID"}

// findUser finds the only user of an email, on a bound connection.
func findUser(conn LDAPConn, cfg LDAPConfig, email string) (LDAPEntry, error) {
	emailAttr := cfg.EmailAttribute
	if emailAttr == "" {
		emailAttr = DefaultLDAPEmailAttribute
	}
	res, err := conn.Search(ldap.NewSearchRequest(cfg.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		2, int(ldapTimeout.Seconds()), false, userFilter(cfg, email), append([]string{emailAttr}, ldapIDAttributes...),
		nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) ||
		ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return LDAPEntry{}, ErrDirectoryNoUser
	}
	if err != nil {
		return LDAPEntry{}, fmt.Errorf("%w: %w", ErrDirectoryUnreachable, err)
	}
	if len(res.Entries) != 1 {
		return LDAPEntry{}, ErrDirectoryNoUser
	}
	e := res.Entries[0]
	entry := LDAPEntry{DN: e.DN, ID: e.DN, Email: strings.ToLower(strings.TrimSpace(e.GetAttributeValue(emailAttr)))}
	for _, attr := range ldapIDAttributes {
		if raw := e.GetRawAttributeValue(attr); len(raw) > 0 {
			if attr == "objectGUID" {
				entry.ID = attr + ":" + hex.EncodeToString(raw)
			} else {
				entry.ID = attr + ":" + string(raw)
			}
			break
		}
	}
	return entry, nil
}

// userFilter is the filter finding the user of an email.
func userFilter(cfg LDAPConfig, email string) string {
	filter := cfg.UserFilter
	if filter == "" {
		filter = DefaultLDAPFilter
	}
	return strings.ReplaceAll(filter, emailPlaceholder, ldap.EscapeFilter(email))
}

// ldapTLSConfig is the TLS configuration of a directory: its host's
// certificate, signed by CACert when set.
func ldapTLSConfig(cfg LDAPConfig) (*tls.Config, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	tlsConfig := &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	if cfg.CACert != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(cfg.CACert)) {
			return nil, errors.New("invalid CA certificate")
		}
		tlsConfig.RootCAs = pool
	}
	return tlsConfig, nil
}

// dialLDAP dials a directory over the network.
func dialLDAP(_ context.Context, addr string, tlsConfig *tls.Config) (LDAPConn, error) {
	conn, err := ldap.DialURL(addr,
		ldap.DialWithDialer(&net.Dialer{Timeout: ldapTimeout}),
		ldap.DialWithTLSConfig(tlsConfig),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to dial %s: %w", addr, err)
	}
	conn.SetTimeout(ldapTimeout)
	return conn, nil
}

// ldapAttribute is an attribute's name.
var ldapAttribute = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

// applyLDAP applies a change to an LDAP configuration: an empty bind
// password keeps the current one.
func applyLDAP(cfg *LDAPConfig, p LDAPConfig) {
	cfg.URL = strings.TrimSpace(p.URL)
	cfg.StartTLS = p.StartTLS
	cfg.CACert = strings.TrimSpace(p.CACert)
	cfg.BindDN = strings.TrimSpace(p.BindDN)
	if p.BindPassword != "" {
		cfg.BindPassword = p.BindPassword
	}
	cfg.BaseDN = strings.TrimSpace(p.BaseDN)
	cfg.UserFilter = strings.TrimSpace(p.UserFilter)
	if cfg.UserFilter == DefaultLDAPFilter {
		cfg.UserFilter = ""
	}
	cfg.EmailAttribute = strings.TrimSpace(p.EmailAttribute)
	if cfg.EmailAttribute == DefaultLDAPEmailAttribute {
		cfg.EmailAttribute = ""
	}
}

// validateLDAP checks an LDAP configuration: TLS only (ldaps://, or
// ldap:// with StartTLS), valid DNs, a filter with `{email}`.
func validateLDAP(cfg LDAPConfig) error {
	u, err := url.Parse(cfg.URL)
	switch {
	case err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != "" && u.Path != "/" || u.Scheme != "ldaps" && u.Scheme != "ldap" || len(cfg.URL) > 512:
		return &ConfigError{Field: "ldap.url", Err: ErrInvalidConfig}
	case u.Scheme == "ldap" && !cfg.StartTLS, u.Scheme == "ldaps" && cfg.StartTLS:
		return &ConfigError{Field: "ldap.start_tls", Err: ErrInvalidConfig}
	case cfg.CACert != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(cfg.CACert)):
		return &ConfigError{Field: "ldap.ca_cert", Err: ErrInvalidConfig}
	case !validDN(cfg.BindDN):
		return &ConfigError{Field: "ldap.bind_dn", Err: ErrInvalidConfig}
	case cfg.BindPassword == "" || len(cfg.BindPassword) > 1024:
		return &ConfigError{Field: "ldap.bind_password", Err: ErrInvalidConfig}
	case !validDN(cfg.BaseDN):
		return &ConfigError{Field: "ldap.base_dn", Err: ErrInvalidConfig}
	case cfg.UserFilter != "" && !validFilter(cfg.UserFilter):
		return &ConfigError{Field: "ldap.user_filter", Err: ErrInvalidConfig}
	case cfg.EmailAttribute != "" && !ldapAttribute.MatchString(cfg.EmailAttribute):
		return &ConfigError{Field: "ldap.email_attribute", Err: ErrInvalidConfig}
	}
	return nil
}

// validDN tells whether s is a distinguished name.
func validDN(s string) bool {
	if s == "" || len(s) > 1024 {
		return false
	}
	_, err := ldap.ParseDN(s)
	return err == nil
}

// validFilter tells whether s is a user filter: an LDAP filter holding
// `{email}`.
func validFilter(s string) bool {
	if len(s) > 1024 || !strings.Contains(s, emailPlaceholder) {
		return false
	}
	_, err := ldap.CompileFilter(strings.ReplaceAll(s, emailPlaceholder, "x"))
	return err == nil
}
