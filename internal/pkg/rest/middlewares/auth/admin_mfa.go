package auth

import (
	"context"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/users"
)

// adminMFA is what an instance admin's session lacks for the instance
// admin routes, when the instance requires a second factor of its admins.
type adminMFA int

const (
	// adminMFAMissing: the session did not pass the admin's second factor.
	adminMFAMissing adminMFA = iota + 1
	// adminMFANoFactor: the admin has no second factor yet.
	adminMFANoFactor
)

const ctxAdminMFAValue = ctxValueKey("admin_mfa")

type ctxValueKey string

// refuseAdminWithoutMFA refuses the instance admin routes to a session
// without a second factor, when the instance requires one of its admins:
// MfaRequired (sign in again) when the admin has one, MfaEnrollmentRequired
// when they must add one first.
func refuseAdminWithoutMFA(r *http.Request) error {
	switch v, _ := r.Context().Value(ctxAdminMFAValue).(adminMFA); v {
	case adminMFAMissing:
		return resterrors.NewMfaRequired()
	case adminMFANoFactor:
		return resterrors.NewMfaEnrollmentRequired()
	default:
		return nil
	}
}

// withAdminMFA tells the instance admin inputs what an instance admin's
// session lacks, when the instance requires a second factor of its admins.
// It reads nothing for other users, nor for a session that passed one. On
// an error it fails closed: the admin routes ask to sign in again.
func (c *Middleware) withAdminMFA(ctx context.Context, sess *repository.Session, usr users.User) context.Context {
	if !usr.InstanceAdmin() || sess.Mfa {
		return ctx
	}
	required, err := c.mfa.RequiredForInstanceAdmins(ctx)
	if err != nil {
		c.logger.Warn("failed to read whether instance admins need a second factor", zap.Error(err))
		return context.WithValue(ctx, ctxAdminMFAValue, adminMFAMissing)
	}
	if !required {
		return ctx
	}
	has, err := c.mfa.HasFactor(ctx, usr.ID())
	if err != nil {
		c.logger.Warn("failed to read whether an instance admin has a second factor", zap.Error(err))
		return context.WithValue(ctx, ctxAdminMFAValue, adminMFAMissing)
	}
	if !has {
		return context.WithValue(ctx, ctxAdminMFAValue, adminMFANoFactor)
	}
	return context.WithValue(ctx, ctxAdminMFAValue, adminMFAMissing)
}
