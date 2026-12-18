package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetBySlug retrieves a project of the session workspace by its
// slug. Same visibility rules as [Resources.HandleGetByID]: a private
// project the caller cannot see is reported as not found.
func (r *Resources) HandleGetBySlug(ctx context.Context, in GetBySlugInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, err := r.projects.GetBySlug(ctx, in.WorkspaceID, in.Slug)
	if errors.Is(err, module.ErrNoSuchProject) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("project does not exist in this workspace"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get project by slug: %w", err)
	}
	if restErr := r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}

	return r.projectDetailOutput(ctx, in.Workspace, authctx.GetUserID(ctx), p)
}

// RegisterGetBySlugRoute registers the GET /by_slug/{slug} route.
func (r *Resources) RegisterGetBySlugRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/by_slug/{slug}", r.HandleGetBySlug,
		route.WithResponse(http.StatusOK, &ProjectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project information")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get project by slug")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Get a project of the session workspace by providing its slug")),
		route.WithScope("tasks:read"),
	)
}
