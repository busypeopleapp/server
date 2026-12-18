package signin

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetProviders lists the providers, whether the instance offers them
// and the redirect URL each needs, for the instance admins' sign-in page.
func (r *Resources) HandleGetProviders(ctx context.Context, _ GetProvidersInput) (route.Response, error) {
	statuses, err := r.signin.Statuses(ctx)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the providers: %w", err)
	}
	out := ProvidersOutput{List: make([]ProviderOutput, 0, len(statuses))}
	for _, s := range statuses {
		out.List = append(out.List, ProviderOutput{
			Provider:    s.Provider,
			Name:        signinPkg.ProviderName(s.Provider),
			Enabled:     s.Enabled,
			Configured:  s.Configured,
			CallbackURL: s.CallbackURL,
		})
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetProvidersRoute registers GET /auth/providers.
func (r *Resources) RegisterGetProvidersRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/providers",
		r.HandleGetProviders,
		route.WithResponse(
			http.StatusOK,
			&ProvidersOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The social sign-in providers, in display order"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists the social sign-in providers")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Lists the social sign-in providers for the instance admins: whether each is switched on and has its credentials (it is offered only with both), and the redirect URL to register at the provider. The switches and credentials are instance settings of the auth category",
			),
		),
	)
}
