package signin

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// LDAPAttemptsWindow is the window of the LDAP sign-in attempts limits.
	LDAPAttemptsWindow = 15 * time.Minute
	// MaxLDAPAttemptsPerAccount is the most LDAP sign-ins of an email in
	// [LDAPAttemptsWindow].
	MaxLDAPAttemptsPerAccount = 10
	// MaxLDAPAttemptsPerAddress is the most LDAP sign-ins from an IP
	// address in [LDAPAttemptsWindow].
	MaxLDAPAttemptsPerAddress = 50
)

var (
	// ErrNoLDAP is an email no LDAP connection of the workspace signs in:
	// it signs in with its password.
	ErrNoLDAP = errors.New("no LDAP connection signs this email in")
	// ErrBadCredentials is a wrong email or password.
	ErrBadCredentials = errors.New("wrong email or password")
	// ErrTooManyAttempts is an email, or an address, with too many LDAP
	// sign-ins lately.
	ErrTooManyAttempts = errors.New("too many sign-in attempts")
	// ErrDirectoryUnavailable is a directory that could not be reached.
	ErrDirectoryUnavailable = errors.New("the directory could not be reached")
)

// LDAPParams is a sign-in with an email and a password in a workspace.
// The password is never kept nor logged.
type LDAPParams struct {
	Workspace types.IDV7
	Email     string
	Password  string
	// Connection is the LDAP connection the user chose; when null, the
	// workspace's LDAP connections that can sign in are tried, when the
	// email is on a domain the workspace verified.
	Connection types.NullIDV7
	// Address is the client's IP address, for the attempts limit.
	Address string
}

// LDAPSignIn signs a user in with their directory password. The identity
// is found by its directory ID, else linked to the account of the
// directory's email on its first sign-in, as a provider's ([FlowError]
// when the account cannot sign in). [ErrNoLDAP] tells that no LDAP
// connection knows the email, which then signs in with its password;
// [ErrBadCredentials] that the directory refused the password.
func (i *Instance) LDAPSignIn(ctx context.Context, p LDAPParams) (SignedIn, error) {
	list, err := i.ldapConnections(ctx, p)
	if err != nil {
		return SignedIn{}, err
	}
	if len(list) == 0 {
		return SignedIn{}, ErrNoLDAP
	}
	if !i.ldapAttempt(ctx, p.Email, p.Address) {
		return SignedIn{}, ErrTooManyAttempts
	}
	for _, c := range list {
		entry, errAuth := i.connections.AuthenticateLDAP(ctx, c, p.Email, p.Password)
		switch {
		case errors.Is(errAuth, connections.ErrDirectoryNoUser):
			continue
		case errors.Is(errAuth, connections.ErrDirectoryBadPassword):
			return SignedIn{}, ErrBadCredentials
		case errAuth != nil:
			i.logger.Warn("failed to sign in at a directory", zap.Stringer("connection", c.ID), zap.Error(errAuth))
			return SignedIn{}, ErrDirectoryUnavailable
		}
		return i.ldapSignedIn(ctx, p.Workspace, c, entry, p.Email)
	}
	if p.Connection.Valid {
		return SignedIn{}, ErrBadCredentials
	}
	return SignedIn{}, ErrNoLDAP
}

// ReauthLDAP confirms it is the user of a session opened with an LDAP
// connection, with their directory password: the directory must still
// know their identity. Other methods are [ErrNotAllowed].
func (i *Instance) ReauthLDAP(
	ctx context.Context,
	user types.IDV7,
	workspace types.NullIDV7,
	method, password string,
) (bool, error) {
	if !isLDAP(method) || !workspace.Valid {
		return false, ErrNotAllowed
	}
	allowed, err := i.connections.MethodAllowed(ctx, workspace.IDV7, method)
	if err != nil {
		return false, err
	}
	if !allowed {
		return false, ErrNotAllowed
	}
	row, err := i.ldapIdentity(ctx, user, method)
	if err != nil || row == nil {
		return false, err
	}
	if !i.ldapAttempt(ctx, row.Email, "") {
		return false, ErrTooManyAttempts
	}
	c, err := i.connection(ctx, method)
	if err != nil {
		return false, err
	}
	entry, err := i.connections.AuthenticateLDAP(ctx, c, row.Email, password)
	switch {
	case errors.Is(err, connections.ErrDirectoryNoUser), errors.Is(err, connections.ErrDirectoryBadPassword):
		return false, nil
	case err != nil:
		i.logger.Warn("failed to check a password at a directory", zap.Stringer("connection", c.ID), zap.Error(err))
		return false, ErrDirectoryUnavailable
	}
	return entry.ID == row.Subject, nil
}

// isLDAP tells whether a provider is an LDAP connection's method.
func isLDAP(provider string) bool {
	kind, _, ok := connections.ParseMethod(provider)
	return ok && kind == connections.KindLDAP
}

// ldapConnections are the LDAP connections a sign-in tries: the one
// chosen, or the workspace's that can sign in, when the email is on a
// domain the workspace verified.
func (i *Instance) ldapConnections(ctx context.Context, p LDAPParams) ([]connections.Connection, error) {
	if p.Connection.Valid {
		c, err := i.connections.GetByID(ctx, p.Connection.IDV7)
		if errors.Is(err, connections.ErrNoSuchConnection) || err == nil &&
			(c.Workspace != p.Workspace || c.Kind != connections.KindLDAP) {
			return nil, ErrBadCredentials
		}
		if err != nil {
			return nil, err
		}
		allowed, err := i.connections.MethodAllowed(ctx, p.Workspace, connections.Method(c))
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, ErrNotAllowed
		}
		return []connections.Connection{c}, nil
	}
	usable, err := i.connections.Usable(ctx, p.Workspace)
	if err != nil {
		return nil, err
	}
	out := []connections.Connection{}
	for _, c := range usable {
		if c.Kind == connections.KindLDAP {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	covered, err := i.covered(ctx, p.Workspace, p.Email)
	if err != nil || !covered {
		return nil, err
	}
	return out, nil
}

// ldapSignedIn finds, or links, the account of a directory's user, as a
// provider's sign-in does, and opens the sign-in. The directory's email is
// the identity's, typed when it has none.
func (i *Instance) ldapSignedIn(
	ctx context.Context,
	workspace types.IDV7,
	c connections.Connection,
	entry connections.LDAPEntry,
	typed string,
) (SignedIn, error) {
	method := connections.Method(c)
	email := entry.Email
	if email == "" {
		email = strings.ToLower(strings.TrimSpace(typed))
	}
	code, err := i.signInCode(ctx, flow{Intent: IntentSignIn, Workspace: workspace, Provider: method},
		Identity{Provider: method, Subject: entry.ID, Email: email})
	if err != nil {
		return SignedIn{}, err
	}
	return i.TradeSignIn(ctx, code, types.NewNullIDV7FromIDV7(&workspace))
}

// checkLDAPSession checks again a session of an LDAP connection: the
// directory must still know the user, under the same ID. A directory that
// does not answer lets the session go on.
func (i *Instance) checkLDAPSession(ctx context.Context, method string, row *repository.AuthIdentity) error {
	c, err := i.connection(ctx, method)
	if errors.Is(err, connections.ErrNoSuchConnection) {
		return ErrSessionRevoked
	}
	if err != nil {
		return err
	}
	entry, err := i.connections.FindLDAP(ctx, c, row.Email)
	if errors.Is(err, connections.ErrDirectoryNoUser) {
		return ErrSessionRevoked
	}
	if err != nil {
		i.logger.Warn("failed to check a session at its directory", zap.Stringer("connection", c.ID), zap.Error(err))
		return nil
	}
	if entry.ID != row.Subject {
		return ErrSessionRevoked
	}
	return nil
}

// ldapIdentity is the identity of a user at an LDAP connection, nil when
// they have none.
func (i *Instance) ldapIdentity(ctx context.Context, user types.IDV7, method string) (*repository.AuthIdentity, error) {
	row, err := i.db.Read().GetRepository().SelectAuthIdentityByUserProvider(ctx,
		&repository.SelectAuthIdentityByUserProviderParams{User: user, Provider: method})
	if db.IsErrNotFound(err) {
		return nil, nil //nolint:nilnil // no identity is not an error
	}
	if err != nil {
		return nil, db.Error(err)
	}
	return row, nil
}

// ldapAttempt counts an LDAP sign-in of an email, from an address when
// known, and tells whether both are under their limits.
func (i *Instance) ldapAttempt(ctx context.Context, email, address string) bool {
	account := i.store.Incr(ctx, "signin_ldap_account:"+hashToken(strings.ToLower(email)), LDAPAttemptsWindow)
	if account > MaxLDAPAttemptsPerAccount {
		return false
	}
	if address == "" {
		return true
	}
	return i.store.Incr(ctx, "signin_ldap_address:"+hashToken(address), LDAPAttemptsWindow) <=
		MaxLDAPAttemptsPerAddress
}
