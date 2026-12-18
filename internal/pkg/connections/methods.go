package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/pkg/types"
)

// Why connections cannot be used ([Instance.Unavailable]).
const (
	// UnavailablePlan is a workspace whose plan does not include them.
	UnavailablePlan = "plan"
	// UnavailableInstance is a kind the instance turned off.
	UnavailableInstance = "instance"
)

// HTTPDiscoverer reads issuers' discovery documents over the network.
type HTTPDiscoverer struct{}

// Discover reads the discovery document of issuer, which must name the
// same issuer.
func (HTTPDiscoverer) Discover(ctx context.Context, issuer string) error {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	ctx = oidc.ClientContext(ctx, &http.Client{Timeout: discoveryTimeout})
	if _, err := oidc.NewProvider(ctx, issuer); err != nil {
		return fmt.Errorf("failed to discover %s: %w", issuer, err)
	}
	return nil
}

// SAMLMetadata reads SAML metadata at url.
func (HTTPDiscoverer) SAMLMetadata(ctx context.Context, url string) ([]byte, error) {
	return FetchSAMLMetadata(ctx, url)
}

// Method is the sign-in method of the sessions opened with a connection,
// as sessions record it: `oidc:<id>`, `saml:<id>` or `ldap:<id>`.
func Method(c Connection) string {
	return c.Kind + ":" + c.ID.String()
}

// ParseMethod returns the kind and the connection of a sign-in method,
// when it is a connection's.
func ParseMethod(method string) (string, types.IDV7, bool) {
	kind, raw, found := strings.Cut(method, ":")
	if !found || kind != KindOIDC && kind != KindSAML && kind != KindLDAP {
		return "", types.IDV7{}, false
	}
	id, err := types.NewIDV7(raw)
	if err != nil {
		return "", types.IDV7{}, false
	}
	return kind, id, true
}

// Unavailable tells why a workspace cannot use connections of a kind: its
// plan ([UnavailablePlan]) or the instance ([UnavailableInstance]); empty
// when it can.
func (i *Instance) Unavailable(ctx context.Context, workspace types.IDV7, kind string) (string, error) {
	return i.unavailable(ctx, workspace, kind)
}

// MethodAllowed tells whether the sessions of a connection's method can
// still work in a workspace: the connection is the workspace's, it is on,
// and the plan and the instance allow its kind.
func (i *Instance) MethodAllowed(ctx context.Context, workspace types.IDV7, method string) (bool, error) {
	_, id, ok := ParseMethod(method)
	if !ok {
		return false, nil
	}
	c, err := i.Get(ctx, workspace, id)
	if errors.Is(err, ErrNoSuchConnection) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return i.usable(ctx, c)
}

// Usable returns the connections of a workspace members can sign in with,
// oldest first.
func (i *Instance) Usable(ctx context.Context, workspace types.IDV7) ([]Connection, error) {
	list, err := i.List(ctx, workspace)
	if err != nil {
		return nil, err
	}
	out := []Connection{}
	for _, c := range list {
		ok, errUsable := i.usable(ctx, c)
		if errUsable != nil {
			return nil, errUsable
		}
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// PasswordAllowed tells whether a workspace lets its members sign in with
// their email and password: its switch ([WorkspacePassword]) is on, or
// none of its connections can sign in, which would lock everyone out.
func (i *Instance) PasswordAllowed(ctx context.Context, workspace types.IDV7) (bool, error) {
	on, err := i.wsSettings.Bool(ctx, workspace, WorkspacePassword)
	if err != nil {
		return false, fmt.Errorf("failed to read the workspace's password switch: %w", err)
	}
	if on {
		return true, nil
	}
	usable, err := i.Usable(ctx, workspace)
	if err != nil {
		return false, err
	}
	return len(usable) == 0, nil
}

// TestLDAP proves that an LDAP connection of a workspace reaches its
// directory with the service account, and finds the user of email when
// given; it changes nothing.
func (i *Instance) TestLDAP(ctx context.Context, workspace, id types.IDV7, email string) (LDAPEntry, error) {
	c, err := i.Get(ctx, workspace, id)
	if err != nil {
		return LDAPEntry{}, err
	}
	if c.LDAP == nil {
		return LDAPEntry{}, ErrNotLDAP
	}
	if email == "" {
		return LDAPEntry{}, i.directory.Check(ctx, *c.LDAP)
	}
	return i.directory.Find(ctx, *c.LDAP, email)
}

// AuthenticateLDAP checks the password of the user of an email at an LDAP
// connection's directory. The password is never kept nor logged.
func (i *Instance) AuthenticateLDAP(ctx context.Context, c Connection, email, password string) (LDAPEntry, error) {
	if c.LDAP == nil {
		return LDAPEntry{}, ErrNotLDAP
	}
	return i.directory.Authenticate(ctx, *c.LDAP, email, password)
}

// FindLDAP finds the user of an email at an LDAP connection's directory.
func (i *Instance) FindLDAP(ctx context.Context, c Connection, email string) (LDAPEntry, error) {
	if c.LDAP == nil {
		return LDAPEntry{}, ErrNotLDAP
	}
	return i.directory.Find(ctx, *c.LDAP, email)
}

// discoveryTimeout bounds reading a discovery document.
const discoveryTimeout = 10 * time.Second

// usable tells whether members can sign in with a connection.
func (i *Instance) usable(ctx context.Context, c Connection) (bool, error) {
	if !c.Enabled {
		return false, nil
	}
	reason, err := i.unavailable(ctx, c.Workspace, c.Kind)
	if err != nil {
		return false, err
	}
	return reason == "", nil
}

// unavailable tells why a workspace cannot use connections of a kind.
func (i *Instance) unavailable(ctx context.Context, workspace types.IDV7, kind string) (string, error) {
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return "", fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	if !ent.Includes(PlanFeature) {
		return UnavailablePlan, nil
	}
	key := SettingOIDC
	switch kind {
	case KindOIDC:
	case KindSAML:
		key = SettingSAML
	case KindLDAP:
		key = SettingLDAP
	default:
		return UnavailableInstance, nil
	}
	on, err := i.settings.GetBool(ctx, auth.SettingsCategory, key)
	if err != nil {
		return "", fmt.Errorf("failed to read the instance's %s switch: %w", kind, err)
	}
	if !on {
		return UnavailableInstance, nil
	}
	return "", nil
}
