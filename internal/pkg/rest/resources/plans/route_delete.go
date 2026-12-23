package plans

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDelete handles the DELETE request to remove a plan, taken off the
// workspaces that have it.
func (r *Resources) HandleDelete(ctx context.Context, in DeleteInput) (http.Header, error) {
	err := r.refuseManaged(ctx, in.ID)
	if errors.Is(err, plansPkg.ErrNoSuchPlan) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = r.workspaces.DeletePlan(ctx, in.ID, authctx.GetUserID(ctx)); err != nil {
		return nil, fmt.Errorf("failed to delete plan: %w", err)
	}
	return nil, nil
}

// RegisterDeleteRoute registers the DELETE /{id} route on the REST server.
func (r *Resources) RegisterDeleteRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{id}",
		r.HandleDelete,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan deleted, or there was none"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The SaaS manages the plan"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a plan")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Delete a plan by providing its identifier. The workspaces that have it are left without a plan: every feature, and no limit. A plan the SaaS manages cannot be deleted here.",
			),
		),
	)
}
