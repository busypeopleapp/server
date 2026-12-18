package integrations

import "context"

// accessKey is the context key of the [Access] of a request.
type accessKey struct{}

// WithAccess returns a context carrying the access of the integration a
// request runs for: the REST auth middleware sets it when the request
// carries an integration's access token.
func WithAccess(ctx context.Context, a Access) context.Context {
	return context.WithValue(ctx, accessKey{}, a)
}

// GetAccess returns the access of the integration a request runs for,
// false when it runs for a person (or anonymously).
func GetAccess(ctx context.Context) (Access, bool) {
	a, ok := ctx.Value(accessKey{}).(Access)
	return a, ok
}

// Grants tells whether the access holds the scope: one of its scopes, or
// a read scope whose write scope it holds.
func (a Access) Grants(scope Scope) bool {
	return Grants(a.Scopes, scope)
}
