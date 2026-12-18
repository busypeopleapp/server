package saas

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetUsage returns what the managed workspaces use, and the
// instance's totals.
func (r *Resources) HandleGetUsage(ctx context.Context, _ UsageInput) (route.Response, error) {
	u, err := r.saas.Usage(ctx)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the usage: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: newUsageOutput(u)}, nil
}

// RegisterGetUsageRoute registers GET /saas/usage.
func (r *Resources) RegisterGetUsageRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/usage",
		r.HandleGetUsage,
		route.WithResponse(http.StatusOK, &UsageOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Usage of the managed workspaces and of the instance")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get the SaaS usage")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"What each managed workspace in use uses, counted as the quotas of its plan count it (call time in the current calendar month, UTC), and the totals of the instance.",
		)),
	)
}
