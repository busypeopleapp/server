package saas

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutPlan creates a managed plan, or brings it to the plan sent.
func (r *Resources) HandlePutPlan(ctx context.Context, in PutPlanInput) (route.Response, error) {
	features := make([]plans.Feature, 0, len(in.Features))
	for _, f := range in.Features {
		features = append(features, plans.Feature(f))
	}
	limits := make(map[plans.LimitKey]int64, len(in.Limits))
	for k, v := range in.Limits {
		limits[plans.LimitKey(k)] = v
	}
	p, created, err := r.saas.PutPlan(ctx, in.ExternalID, saasPkg.PlanSpec{
		Name:             in.Name,
		Description:      in.Description,
		Users:            in.Users,
		Storage:          in.Storage,
		Messages:         in.Messages,
		Projects:         in.Projects,
		Documents:        in.Documents,
		CallParticipants: in.CallParticipants,
		CallHours:        in.CallHours,
		Features:         features,
		Limits:           limits,
	})
	if err != nil {
		return route.Response{}, planError(locale.Get(ctx), err)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return route.Response{StatusCode: status, Response: newPlanOutput(p)}, nil
}

// RegisterPutPlanRoute registers PUT /saas/plans/{external_id}.
func (r *Resources) RegisterPutPlanRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/plans/{external_id}",
		r.HandlePutPlan,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &PlanOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan as sent")),
		route.WithResponse(http.StatusCreated, &PlanOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan created")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Another plan has this name, or the plan was created at the same time")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid plan, unknown features or limits")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Put a SaaS plan")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Create the plan the SaaS manages under this identifier, or bring it to the plan sent: a limit left out is unlimited, a feature left out is not included. Sending the same plan again changes nothing. Instance admins cannot change it.",
		)),
	)
}

// HandleDeletePlan deletes a managed plan.
func (r *Resources) HandleDeletePlan(ctx context.Context, in PlanInput) (http.Header, error) {
	if err := r.saas.DeletePlan(ctx, in.ExternalID); err != nil {
		return nil, planError(locale.Get(ctx), err)
	}
	return nil, nil
}

// RegisterDeletePlanRoute registers DELETE /saas/plans/{external_id}.
func (r *Resources) RegisterDeletePlanRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/plans/{external_id}",
		r.HandleDeletePlan,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Plan deleted, or there was none")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspaces still have the plan")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a SaaS plan")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Delete the plan the SaaS manages under this identifier, once no workspace has it. Nothing happens when there is none.",
		)),
	)
}

// planError maps the errors of the managed plans to REST errors.
func planError(loc i18n.Locale, err error) error {
	switch {
	case errors.Is(err, plans.ErrNameAlreadyExists):
		restErr := resterrors.NewConflict(loc.Get("another plan has this name"))
		restErr.FieldError("name", loc.Get("already used"))
		return restErr
	case errors.Is(err, plans.ErrUsedExternalID):
		return resterrors.NewConflict(loc.Get("the plan was created at the same time: try again"))
	case errors.Is(err, plans.ErrUnknownFeature):
		restErr := resterrors.NewInvalidRequest(loc.Get("unknown feature"))
		restErr.FieldError("features", loc.Get("unknown feature"))
		return restErr
	case errors.Is(err, plans.ErrUnknownLimit):
		restErr := resterrors.NewInvalidRequest(loc.Get("unknown limit"))
		restErr.FieldError("limits", loc.Get("unknown limit"))
		return restErr
	case errors.Is(err, saasPkg.ErrPlanInUse):
		return resterrors.NewConflict(loc.Get("workspaces still have this plan"))
	default:
		return fmt.Errorf("failed to manage the plan: %w", err)
	}
}
