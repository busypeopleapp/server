package plans

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID handles retrieving a plan by its identifier.
func (r *Resources) HandleGetByID(ctx context.Context, in GetInput) (route.Response, error) {
	q, err := r.plans.Get(ctx, in.ID)
	if errors.Is(err, plansPkg.ErrNoSuchPlan) {
		return route.Response{}, resterrors.NewNotFound(
			locale.Get(ctx).Get("plan does not exist"),
		)
	}
	if err != nil {
		return route.Response{}, err
	}

	out := getPlanOutput(q)
	count, err := r.plans.WorkspacesCount(ctx, q.ID())
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to count the workspaces of the plan: %w", err)
	}
	out.Workspaces = numbers.Unsigned[uint64](count)
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   out,
	}, nil
}

// RegisterGetByIDRoute registers the GET /{id} route on the REST server.
func (r *Resources) RegisterGetByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}",
		r.HandleGetByID,
		route.WithResponse(
			http.StatusOK,
			&PlanOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get plan by id")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Get plan information by providing its identifier"),
		),
	)
}
