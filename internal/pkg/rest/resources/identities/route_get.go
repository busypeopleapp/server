package identities

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet lists the identities linked to the caller's account.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	list, err := r.signin.Identities(ctx, in.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the identities: %w", err)
	}
	out := ListOutput{List: make([]IdentityOutput, 0, len(list))}
	for _, id := range list {
		out.List = append(out.List, getIdentityOutput(id))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetRoute registers GET /users/me/identities.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/me/identities",
		r.HandleGet,
		route.WithResponse(
			http.StatusOK,
			&ListOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The identities linked to the account, oldest first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists the user's identities")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Lists the identities at sign-in providers linked to the user's account. An identity is linked on its first sign-in with a verified email, or from the profile with POST /auth/{provider}/link",
			),
		),
	)
}
