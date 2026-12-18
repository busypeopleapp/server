package mfa

import (
	"errors"
	"time"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db/repository"
	mfaPkg "busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// requireRecentAuth refuses a change to the second factors from a session
// that did not prove who its user is in the last minutes: a stolen session
// must not be enough to replace them. A session restricted to the
// enrollment has just signed in and passes.
func requireRecentAuth(sess *repository.Session) error {
	if !auth.RecentlyAuthenticated(sess, time.Now()) {
		return resterrors.NewRecentAuthRequired()
	}
	return nil
}

// mfaError is the REST error of an error of the mfa package, with ok
// false for other errors.
func mfaError(err error) (*resterrors.Error, bool) {
	switch {
	case errors.Is(err, mfaPkg.ErrKindDisabled):
		return resterrors.NewForbidden(), true
	case errors.Is(err, mfaPkg.ErrNoSuchEnrollment),
		errors.Is(err, mfaPkg.ErrNoSuchFactor),
		errors.Is(err, mfaPkg.ErrNoSuchBrowser):
		return resterrors.NewNotFound(), true
	case errors.Is(err, mfaPkg.ErrInvalidCode):
		return resterrors.NewMfaInvalid(), true
	case errors.Is(err, mfaPkg.ErrNoFactor):
		return resterrors.NewMfaNotSetUp(), true
	}
	return nil, false
}
