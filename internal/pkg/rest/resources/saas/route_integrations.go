package saas

import (
	"context"
	"errors"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// integrationTimeout is how long putting an integration may take: its
// manifest and logo are fetched, then it is set up, which it has 10 seconds
// for.
const integrationTimeout = 45 * time.Second

// HandlePutIntegration has an integration in place and set up in a managed
// workspace.
func (r *Resources) HandlePutIntegration(ctx context.Context, in PutIntegrationInput) (route.Response, error) {
	i, added, err := r.saas.PutIntegration(ctx, in.ExternalID, in.ManifestURL)
	if err != nil {
		return route.Response{}, integrationError(locale.Get(ctx), err)
	}
	status := http.StatusOK
	if added {
		status = http.StatusCreated
	}
	return route.Response{StatusCode: status, Response: newIntegrationOutput(i)}, nil
}

// RegisterPutIntegrationRoute registers
// PUT /saas/workspaces/{external_id}/integrations.
func (r *Resources) RegisterPutIntegrationRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/workspaces/{external_id}/integrations",
		r.HandlePutIntegration,
		route.WithDecodeBody(),
		route.WithRouteTimeout(integrationTimeout),
		route.WithResponse(
			http.StatusOK,
			&IntegrationOutput{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The workspace had it: set up now if it waited for its setup, else unchanged, one an admin removed included (see its state)",
			),
		),
		route.WithResponse(http.StatusCreated, &IntegrationOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Integration added and set up")),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The SaaS API is disabled (SaaSDisabled), integrations are off (IntegrationsOff, its detail naming the switch: instance, plan or workspace), or the workspace has as many as it may (PlanQuota)",
			),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or it is deleted")),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The manifest could not be fetched (ManifestUnreachable) or is invalid (InvalidManifest, its details naming the problems)",
			),
		),
		route.WithResponse(
			http.StatusBadGateway,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The integration did not confirm its setup (IntegrationSetupFailed): it is in the workspace and waits for its setup, which the same call tries again",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Put an integration in a SaaS workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Add the integration of this manifest to the workspace the SaaS manages under this identifier, with the scopes and events it asks for, and set it up without an admin's browser: the instance posts the setup code to the integration. Integrations are turned on in the workspace when nobody ever set it; an admin who turned them off keeps them off. Sending it again is safe: it only sets up an integration that still waits for it, and never brings back one that an admin removed.",
		)),
	)
}

// integrationError maps the errors of putting an integration to REST errors.
func integrationError(loc i18n.Locale, err error) error {
	var unavailable *integrations.UnavailableError
	var invalid *integrations.ManifestError
	switch {
	case errors.As(err, &unavailable):
		return resterrors.NewIntegrationsOff(string(unavailable.By))
	case errors.Is(err, integrations.ErrLimit):
		return resterrors.NewPlanQuota(loc.Get("the workspace has as many integrations as it may"))
	case errors.As(err, &invalid):
		return resterrors.NewInvalidManifest(invalid.Problems...)
	case errors.Is(err, integrations.ErrUnreachable):
		return resterrors.NewManifestUnreachable(err.Error())
	case errors.Is(err, integrations.ErrSetupFailed):
		return resterrors.NewIntegrationSetupFailed(err.Error())
	default:
		return workspaceError(loc, err)
	}
}
