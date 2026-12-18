package integrations

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCalls lists the API calls of an integration of the workspace,
// newest first.
func (r *Resources) HandleGetCalls(ctx context.Context, in CallsInput) (route.Response, error) {
	calls, total, err := r.integrations.Calls(ctx, in.WorkspaceID, in.ID, in.Limit(), in.Offset())
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	out := slicesteroid.Map(calls, getCallOutput)
	resp, restErr := route.MakePaginatedResponse(ctx, CallsListOutput{List: out}, int64(len(out)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterCallsRoutes registers the call history route.
func (r *Resources) RegisterCallsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/calls", r.HandleGetCalls,
		route.WithPagination(),
		route.WithPaginatedResponse(&CallsListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "API calls, newest first")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such integration in the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List an integration's calls")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The REST API calls an integration of the workspace made with its tokens, newest first, never their bodies nor answers: the route's template, the scope it declares, the status and outcome, what the path named and the duration. Of the calls refused past its calls per minute, the first of each minute only. Kept integrations.calls_retention_days days.",
		)),
	)
}

// getCallOutput is an integration's call.
func getCallOutput(c module.Call) CallOutput {
	out := CallOutput{
		ID:         c.ID,
		Method:     c.Method,
		Route:      c.Route,
		Status:     c.Status,
		Outcome:    string(c.Outcome),
		DurationMS: c.Duration.Milliseconds(),
		CreatedAt:  c.CreatedAt,
	}
	if c.Scope != "" {
		out.Scope = new(c.Scope)
	}
	if c.Target != nil {
		out.Target = &CallTargetOutput{Type: c.Target.Type, ID: c.Target.ID}
	}
	return out
}
