package signin

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/pkg/types"
)

// Path is where the sign-in routes of the providers live, on the API:
// `/auth/<provider>/start` and `/auth/<provider>/callback`.
const Path = "/auth"

// ProviderStatus is the state of a provider on the instance.
type ProviderStatus struct {
	Provider string
	// Enabled tells that its switch is on, Configured that its
	// credentials are set: it is offered with both.
	Enabled    bool
	Configured bool
	// CallbackURL is the redirect URL to register at the provider.
	CallbackURL string
}

// Enabled tells whether the instance offers a provider: its switch is on
// and its credentials are set.
func (i *Instance) Enabled(ctx context.Context, provider string) (bool, error) {
	if isConnection(provider) {
		c, err := i.connection(ctx, provider)
		if errors.Is(err, connections.ErrNoSuchConnection) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return i.connections.MethodAllowed(ctx, c.Workspace, provider)
	}
	if !KnownProvider(provider) {
		return false, nil
	}
	on, err := i.settings.GetBool(ctx, SettingsCategory, SettingMethod(provider))
	if err != nil {
		return false, fmt.Errorf("failed to read the %s switch: %w", provider, err)
	}
	if !on {
		return false, nil
	}
	return configured(ctx, i.settings, provider)
}

// Allowed tells whether a workspace offers a provider: the instance offers
// it and the workspace's switch is on. A connection's method is allowed in
// its own workspace, while it can sign in.
func (i *Instance) Allowed(ctx context.Context, workspace types.IDV7, provider string) (bool, error) {
	if isConnection(provider) {
		return i.connections.MethodAllowed(ctx, workspace, provider)
	}
	on, err := i.Enabled(ctx, provider)
	if err != nil || !on {
		return false, err
	}
	on, err = i.wsSettings.Bool(ctx, workspace, WorkspaceMethod(provider))
	if err != nil {
		return false, fmt.Errorf("failed to read the workspace's %s switch: %w", provider, err)
	}
	return on, nil
}

// PasswordAllowed tells whether a workspace lets its members sign in with
// their email and password: its switch is on, or none of its connections
// can sign in.
func (i *Instance) PasswordAllowed(ctx context.Context, workspace types.IDV7) (bool, error) {
	return i.connections.PasswordAllowed(ctx, workspace)
}

// WorkspaceProviders lists the providers a workspace offers, in display
// order.
func (i *Instance) WorkspaceProviders(ctx context.Context, workspace types.IDV7) ([]string, error) {
	out := []string{}
	for _, p := range Providers {
		on, err := i.Allowed(ctx, workspace, p)
		if err != nil {
			return nil, err
		}
		if on {
			out = append(out, p)
		}
	}
	return out, nil
}

// StartURL is where the browser goes to sign in with a provider in a
// workspace. The web app may append return, intent and activation.
func (i *Instance) StartURL(provider string, workspace types.IDV7) string {
	return i.routeBase(provider) + "/start?" + url.Values{"workspace": {workspace.String()}}.Encode()
}

// CallbackURL is the redirect URL to register at a provider; for a SAML
// connection, its assertion consumer service; none for an LDAP one.
func (i *Instance) CallbackURL(provider string) string {
	if isLDAP(provider) {
		return ""
	}
	if isSAML(provider) {
		return i.routeBase(provider) + "/acs"
	}
	return i.routeBase(provider) + "/callback"
}

// Statuses tells, for each provider, whether the instance offers it and
// where it calls back.
func (i *Instance) Statuses(ctx context.Context) ([]ProviderStatus, error) {
	out := make([]ProviderStatus, 0, len(Providers))
	for _, p := range Providers {
		on, err := i.settings.GetBool(ctx, SettingsCategory, SettingMethod(p))
		if err != nil {
			return nil, fmt.Errorf("failed to read the %s switch: %w", p, err)
		}
		ok, err := configured(ctx, i.settings, p)
		if err != nil {
			return nil, err
		}
		out = append(out, ProviderStatus{Provider: p, Enabled: on, Configured: ok, CallbackURL: i.CallbackURL(p)})
	}
	return out, nil
}

// MethodName is the name of a session's sign-in method, as its button
// shows it: the provider's, or the connection's. A password, or a
// connection removed since, has none.
func (i *Instance) MethodName(ctx context.Context, method string) (string, bool) {
	if KnownProvider(method) {
		return ProviderName(method), true
	}
	if !isConnection(method) {
		return "", false
	}
	c, err := i.connection(ctx, method)
	if err != nil {
		if !errors.Is(err, connections.ErrNoSuchConnection) {
			i.logger.Warn("failed to read a session's connection", zap.Error(err))
		}
		return "", false
	}
	return c.Name, true
}
