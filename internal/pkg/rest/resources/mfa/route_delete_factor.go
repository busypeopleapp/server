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

// HandleDeleteFactor removes a second factor of the caller. Removing the
// last one also drops the recovery codes and the trusted browsers.
func (r *Resources) HandleDeleteFactor(ctx context.Context, in DeleteFactorInput) (http.Header, error) {
	if err := requireRecentAuth(&in.Session); err != nil {
		return nil, err
	}
	if err := r.mfa.DeleteFactor(ctx, in.User.ID(), in.ID); err != nil {
		if restErr, ok := mfaError(err); ok {
			return nil, restErr
		}
		return nil, fmt.Errorf("failed to remove the factor: %w", err)
	}
	return nil, nil
}

// RegisterDeleteFactorRoute registers DELETE /users/me/mfa/{factor_id}.
func (r *Resources) RegisterDeleteFactorRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/me/mfa/{factor_id}",
		r.HandleDeleteFactor,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The factor is removed"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The session's sign-in is not recent: POST /sessions/reauth first"),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user has no such factor"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Removes a second factor")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Removes a second factor of the user. Removing the last one also drops the recovery codes and the trusted browsers. Needs a recent sign-in",
			),
		),
	)
}
