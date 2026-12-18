package mfa

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteReset removes every second factor of a user who lost them
// all, with their recovery codes and trusted browsers. Their next sign-in
// asks them to add one again where a second factor is required.
func (r *Resources) HandleDeleteReset(ctx context.Context, in DeleteResetInput) (http.Header, error) {
	if err := r.mfa.Reset(ctx, in.UserID, in.User.ID()); err != nil {
		return nil, fmt.Errorf("failed to reset the second factors: %w", err)
	}
	return nil, nil
}

// RegisterDeleteResetRoute registers DELETE /users/{user_id}/mfa.
func (r *Resources) RegisterDeleteResetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{user_id}/mfa",
		r.HandleDeleteReset,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user's second factors are removed"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Resets a user's second factors")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Removes every second factor of a user who lost them all, with their recovery codes and trusted browsers. Instance admins only; written to the admin logs",
			),
		),
	)
}
