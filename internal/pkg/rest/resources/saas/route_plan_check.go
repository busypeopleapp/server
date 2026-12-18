package saas

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleCheckPlan tells what a managed workspace uses beyond a plan.
func (r *Resources) HandleCheckPlan(ctx context.Context, in PlanCheckInput) (route.Response, error) {
	check, err := r.saas.CheckPlan(ctx, in.ExternalID, in.Plan)
	if err != nil {
		return route.Response{}, workspaceError(locale.Get(ctx), err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: newPlanCheckOutput(check)}, nil
}

// RegisterCheckPlanRoute registers POST /saas/workspaces/{external_id}/plan-check.
func (r *Resources) RegisterCheckPlanRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/workspaces/{external_id}/plan-check",
		r.HandleCheckPlan,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &PlanCheckOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "What the plan would change")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or it is deleted")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown plan")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Check a plan for a SaaS workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"What the workspace uses beyond a plan, before giving it: members, files, messages, projects, pages, sign-in connections and integrations to reduce first, and the settings the plan would turn off or lower. Nothing changes. The hours of calls are left out, as they start again each month.",
		)),
	)
}
