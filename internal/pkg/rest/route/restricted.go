package route

import (
	"context"
	"net/http"
)

const ctxAllowRestrictedValue = ctxValueKey("allow_restricted")

// WithAllowedInRestrictedSession lets a session restricted to adding a
// second factor (opened in a workspace that requires one, by a user who
// has none) reach the route. Keep it to the session routes and the
// enrollment routes.
func WithAllowedInRestrictedSession() Option {
	return func(opts *Options) error {
		opts.AllowRestrictedSession = true
		return nil
	}
}

// WithAllowRestrictedSession returns a context telling whether the route
// serves restricted sessions, for the auth inputs.
func WithAllowRestrictedSession(ctx context.Context, allowed bool) context.Context {
	return context.WithValue(ctx, ctxAllowRestrictedValue, allowed)
}

// AllowsRestrictedSession tells whether the route of the request serves
// sessions restricted to adding a second factor.
func AllowsRestrictedSession(r *http.Request) bool {
	allowed, _ := r.Context().Value(ctxAllowRestrictedValue).(bool)
	return allowed
}
