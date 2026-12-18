package route

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

// Scope is what an integration's token must hold to call a route: an
// integration scope (`tasks:read`, `chats:write`, ...), or
// [ScopeAnyIntegration]. A route without one refuses integration tokens:
// nothing is opened to integrations by accident. The rest server checks
// at start that each scope is one the integrations know.
type Scope string

// ScopeAnyIntegration opens a route to every integration token, whatever
// its scopes: the bot's own profile and the workspace's members. A route
// whose handler decides by what it reads (a file follows the area it is
// attached to) also uses it, and checks the scope itself.
const ScopeAnyIntegration Scope = "*"

// scopePattern is what an integration scope looks like.
var scopePattern = regexp.MustCompile(`^[a-z]+:(read|write)$`)

const ctxScopeValue = ctxValueKey("integration_scope")

// WithScope opens the route to integration tokens holding `scope`
// (`<area>:read` or `<area>:write`; a write scope includes its read
// scope). See [Scope].
func WithScope(scope string) Option {
	return func(opts *Options) error {
		if !scopePattern.MatchString(scope) {
			return fmt.Errorf("invalid integration scope %q: want <area>:read or <area>:write", scope)
		}
		if opts.Scope != "" {
			return errors.New("the route already has an integration scope")
		}
		opts.Scope = Scope(scope)
		return nil
	}
}

// WithAnyIntegration opens the route to every integration token, whatever
// its scopes. See [ScopeAnyIntegration].
func WithAnyIntegration() Option {
	return func(opts *Options) error {
		if opts.Scope != "" {
			return errors.New("the route already has an integration scope")
		}
		opts.Scope = ScopeAnyIntegration
		return nil
	}
}

// WithScopeContext returns a context carrying the integration scope of
// the route a request runs, for the input checks.
func WithScopeContext(ctx context.Context, scope Scope) context.Context {
	return context.WithValue(ctx, ctxScopeValue, scope)
}

// GetScope returns the integration scope of the route a request runs:
// empty when the route refuses integration tokens.
func GetScope(ctx context.Context) Scope {
	s, _ := ctx.Value(ctxScopeValue).(Scope)
	return s
}
