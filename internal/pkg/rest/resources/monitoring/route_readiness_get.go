package monitoring

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// RegisterReadinessRoute registers the readiness GET route on the server.
func (r *Resources) RegisterReadinessRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/readiness",
		r.HandleReadiness,
		route.WithResponse(
			http.StatusOK,
			&ReadinessOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Service is ready: no check is red"),
		),
		route.WithResponse(
			http.StatusServiceUnavailable,
			&ReadinessOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Service is not ready: at least one check is red"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Tells if service is ready")),
		// The orchestrator's probes come anonymously, often all from one
		// address (the node's): they must never be refused.
		route.WithoutRatelimitAnonymous(),
		// An internal tool for the orchestrator: not part of the API clients use.
		route.WithoutSpecs(),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the readiness of the service for orchestration and monitoring systems (e.g. Kubernetes), with the health of each of its dependencies: green when it works, yellow when it does not fully work but the service still serves its requests, red when the service cannot serve them. The service is ready when no check is red. Instance administrators also get why a check is not green, and its measures.",
			),
		),
	)
}

// HandleReadiness runs the health checks: 200 when none is red, 503
// otherwise, with the health of each check.
func (r *Resources) HandleReadiness(ctx context.Context, input ReadinessGetInput) (route.Response, error) {
	report := r.health.Run(ctx)

	status := http.StatusOK
	if report.Status == health.StatusRed {
		status = http.StatusServiceUnavailable
	}
	withDetails := input.User != nil && input.User.InstanceAdmin()

	return route.Response{
		StatusCode: status,
		Response:   getReadinessOutput(report, withDetails),
	}, nil
}
