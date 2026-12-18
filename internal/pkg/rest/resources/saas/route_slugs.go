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

// HandleGetSlug tells whether a new workspace could take a slug.
func (r *Resources) HandleGetSlug(ctx context.Context, in SlugInput) (route.Response, error) {
	status, err := r.saas.CheckSlug(ctx, in.Slug)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check a slug: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   SlugOutput{Slug: in.Slug, Status: string(status)},
	}, nil
}

// RegisterGetSlugRoute registers GET /saas/slugs/{slug}.
func (r *Resources) RegisterGetSlugRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/slugs/{slug}",
		r.HandleGetSlug,
		route.WithResponse(http.StatusOK, &SlugOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Whether a new workspace could take the slug")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Check a workspace slug")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Whether a new workspace could take this slug, checked as it is sent: free, taken (by a deleted workspace waiting for its purge too), reserved by the instance, or invalid. A free slug is not held: creating the workspace can still find it taken.",
		)),
	)
}
