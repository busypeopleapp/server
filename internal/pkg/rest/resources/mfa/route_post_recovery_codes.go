package mfa

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostRecoveryCodes gives the caller a new set of recovery codes,
// shown once: the old ones stop working.
func (r *Resources) HandlePostRecoveryCodes(ctx context.Context, in PostRecoveryCodesInput) (route.Response, error) {
	if err := requireRecentAuth(&in.Session); err != nil {
		return route.Response{}, err
	}
	codes, err := r.mfa.NewRecoveryCodes(ctx, in.User.ID())
	if err != nil {
		if restErr, ok := mfaError(err); ok {
			return route.Response{}, restErr
		}
		return route.Response{}, fmt.Errorf("failed to create the recovery codes: %w", err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: RecoveryCodesOutput{RecoveryCodes: codes}}, nil
}

// RegisterPostRecoveryCodesRoute registers POST /users/me/mfa/recovery-codes.
func (r *Resources) RegisterPostRecoveryCodesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/me/mfa/recovery-codes",
		r.HandlePostRecoveryCodes,
		route.WithRatelimitAuthenticated(10),
		route.WithResponse(
			http.StatusCreated,
			&RecoveryCodesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The new recovery codes, shown once"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The session's sign-in is not recent: POST /sessions/reauth first"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewMfaNotSetUp(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user has no second factor"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Replaces the recovery codes")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gives the user a new set of recovery codes, shown once: the old ones stop working. Needs a second factor and a recent sign-in",
			),
		),
	)
}
