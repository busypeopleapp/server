package monitoring

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// RegisterLivenessRoute registers the liveness GET route on the server.
func (r *Resources) RegisterLivenessRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/liveness",
		func(_ context.Context, _ LivenessGetInput) (http.Header, error) {
			return nil, nil
		},
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Service is alive")),
		// The orchestrator's probes come anonymously, often all from one
		// address (the node's): they must never be refused.
		route.WithoutRatelimitAnonymous(),
		// An internal tool for the orchestrator: not part of the API clients use.
		route.WithoutSpecs(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Tells if service is alive")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the liveness of the service for orchestration and monitoring systems (e.g. Kubernetes). This endpoint is used by load balancers to determine whether the service is running and alive.",
			),
		),
	)
}
