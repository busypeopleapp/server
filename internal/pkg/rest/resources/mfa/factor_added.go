package mfa

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	mfaPkg "busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/route"
)

// factorAdded answers the confirmation of a factor, err its error. The
// session then counts as having passed a second factor, which lifts its
// enrollment restriction.
func (r *Resources) factorAdded(
	ctx context.Context,
	sess *repository.Session,
	factor mfaPkg.Factor,
	codes []string,
	err error,
) (route.Response, error) {
	if err != nil {
		if restErr, ok := mfaError(err); ok {
			return route.Response{}, restErr
		}
		return route.Response{}, fmt.Errorf("failed to confirm the enrollment: %w", err)
	}
	if !sess.Mfa || sess.Restricted.Valid {
		if _, err = r.auth.MFAPassed(ctx, sess.ID); err != nil {
			return route.Response{}, fmt.Errorf("failed to update the session: %w", err)
		}
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   ConfirmOutput{Factor: getFactorOutput(factor), RecoveryCodes: codes},
	}, nil
}
