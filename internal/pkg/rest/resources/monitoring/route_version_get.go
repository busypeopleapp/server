package monitoring

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/version"
)

//go:generate bptool inputs -in $GOFILE

// RegisterVersionRoute registers the version GET route on the server.
func (r *Resources) RegisterVersionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/version",
		r.HandleVersion,
		// An app too old for the instance still reads it, to tell its user.
		route.WithAnyAppVersion(),
		route.WithResponse(http.StatusOK, &VersionOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Version of the server")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Tells the version of the server")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the version of the server, a semantic version (v1.2.3): a client checks with it that it speaks the same API, the same major version, with no route it does not know of.",
			),
		),
	)
}

// HandleVersion returns the version of the server.
func (r *Resources) HandleVersion(_ context.Context, _ VersionGetInput) (route.Response, error) {
	return route.Response{
		StatusCode: http.StatusOK,
		Response: VersionOutput{
			Version: version.Semver(),
			Build:   version.Build(),
		},
	}, nil
}
