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
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatch handles the PATCH request to update a plan.
func (r *Resources) HandlePatch(ctx context.Context, in PatchInput) (route.Response, error) {
	err := r.refuseManaged(ctx, in.ID)
	if errors.Is(err, plansPkg.ErrNoSuchPlan) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("plan does not exist"))
	}
	if err != nil {
		return route.Response{}, err
	}
	var features *[]plansPkg.Feature
	if in.Features != nil {
		features = new(toFeatures(*in.Features))
	}
	q, err := r.plans.Update(ctx, in.ID, plansPkg.UpdateParams{
		Name:             in.Name,
		Users:            in.Users,
		Storage:          in.Storage,
		Messages:         in.Messages,
		Projects:         in.Projects,
		Documents:        in.Documents,
		CallParticipants: in.CallParticipants,
		CallHours:        in.CallHours,
		Description:      in.Description,
		Features:         features,
		Limits:           toLimits(in.Limits),
	})
	if err != nil {
		if e := contentsError(ctx, err); e != nil {
			return route.Response{}, e
		}
		if errors.Is(err, plansPkg.ErrNoSuchPlan) {
			return route.Response{}, resterrors.NewNotFound(
				locale.Get(ctx).Get("plan does not exist"),
			)
		}
		if errors.Is(err, plansPkg.ErrNameAlreadyExists) {
			return route.Response{}, resterrors.NewConflict(
				locale.Get(ctx).Get("name already exists"),
			)
		}
		return route.Response{}, fmt.Errorf("failed to update plan: %w", err)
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

// RegisterPatchRoute registers the PATCH /{id} route on the REST server.
func (r *Resources) RegisterPatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{id}",
		r.HandlePatch,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&PlanOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated plan information"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The SaaS manages the plan"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan does not exist"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown feature or limit"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a plan")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Update plan properties by providing its identifier. A plan the SaaS manages cannot be changed here.",
			),
		),
	)
}

// refuseManaged refuses to change a plan the SaaS manages (403
// SaaSManaged); [plansPkg.ErrNoSuchPlan] when there is no such plan.
func (r *Resources) refuseManaged(ctx context.Context, id types.IDV7) error {
	p, err := r.plans.Get(ctx, id)
	if errors.Is(err, plansPkg.ErrNoSuchPlan) {
		return err
	}
	if err != nil {
		return fmt.Errorf("failed to get plan: %w", err)
	}
	if p.ExternalID() != nil {
		return resterrors.NewSaaSManaged()
	}
	return nil
}
