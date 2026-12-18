// Package authctx provides context helpers for storing and retrieving
// authentication data (token, session, user) on a request context.
//
// It lives in a low-level package so that any code path that needs to
// read auth data from a context can do so without depending on the
// HTTP middleware that populates it.
package authctx

import (
	"context"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

type ctxValueKey string

var (
	ctxTokenValue   = ctxValueKey("token")
	ctxSessionValue = ctxValueKey("session")
	ctxUserValue    = ctxValueKey("user")
)

// WithToken returns a context with the given token set.
func WithToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, ctxTokenValue, token)
}

// WithSession returns a context with the given session set.
func WithSession(ctx context.Context, sess *repository.Session) context.Context {
	return context.WithValue(ctx, ctxSessionValue, sess)
}

// WithUser returns a context with the given user set.
func WithUser(ctx context.Context, usr users.User) context.Context {
	return context.WithValue(ctx, ctxUserValue, usr)
}

// GetToken returns the session token from a context.
// Can be empty if not authenticated.
func GetToken(ctx context.Context) string {
	tok, ok := ctx.Value(ctxTokenValue).(string)
	if !ok {
		return ""
	}
	return tok
}

// GetSession returns the session from a context.
// Can be nil if not authenticated.
func GetSession(ctx context.Context) *repository.Session {
	sess, ok := ctx.Value(ctxSessionValue).(*repository.Session)
	if !ok {
		return nil
	}
	return sess
}

// GetUser returns the user from a context.
// Can be nil if not authenticated.
func GetUser(ctx context.Context) users.User {
	usr, _ := ctx.Value(ctxUserValue).(users.User)
	return usr
}

// GetUserID returns a pointer to the authenticated user's ID from ctx, or nil
// if no user is bound. Convenient for fields like `adminlogs.CreateParams.Admin`.
func GetUserID(ctx context.Context) *types.IDV7 {
	usr := GetUser(ctx)
	if usr == nil {
		return nil
	}
	id := usr.ID()
	return &id
}
