// Package guestsrest is what the REST resources inviting people from
// outside the workspace have in common. See README.md.
package guestsrest

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// Error maps the errors of inviting people by email to REST errors, the
// addresses refused each as an error of `field`; nil for any other error.
func Error(ctx context.Context, err error, field string) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, guests.ErrNoMailing):
		return resterrors.NewNoMailing()
	case errors.Is(err, guests.ErrUnavailable):
		return resterrors.NewGuestAccessDisabled()
	}
	if limit, ok := errors.AsType[*guests.LimitError](err); ok {
		if limit.Workspace {
			return resterrors.NewGuestLimitWorkspace()
		}
		return resterrors.NewGuestLimitMember()
	}
	e := resterrors.NewInvalidRequest()
	if errors.Is(err, guests.ErrInvalidInvites) {
		e.FieldError(field, loc.Get("invite 1 to 20 people at once"))
		return e
	}
	if errors.Is(err, guests.ErrTooManyCallGuests) {
		e.FieldError(field, loc.Get("a call takes up to 5 people from outside the workspace"))
		return e
	}
	if bad, ok := errors.AsType[*guests.AddressesError](err); ok {
		for _, a := range bad.Addresses {
			// @gettext:%s is what was given as an email address
			e.FieldError(field, loc.Get("%s is not a valid email address", a))
		}
		return e
	}
	if members, ok := errors.AsType[*guests.MembersError](err); ok {
		for _, a := range members.Addresses {
			// @gettext:%s is an email address
			e.FieldError(field, loc.Get("%s is a member of the workspace: invite them as a member", a))
		}
		return e
	}
	return nil
}
