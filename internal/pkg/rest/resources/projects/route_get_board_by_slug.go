package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetBoardBySlug returns one board of the project by its slug.
// Same rules as [Resources.HandleGetBoard].
func (r *Resources) HandleGetBoardBySlug(ctx context.Context, in GetBoardBySlugInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}

	b, err := r.projects.GetBoardBySlug(ctx, in.ID, in.Slug)
	if errors.Is(err, module.ErrNoSuchBoard) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("board does not exist"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get board by slug: %w", err)
	}
	if restErr = r.requireBoardReadable(ctx, in.Workspace, p, b, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	out, errOut := r.boardOutputs(ctx, p, b)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusOK, Response: out[0]}, nil
}

// RegisterGetBoardBySlugRoute registers GET /{id}/boards/by_slug/{slug}.
func (r *Resources) RegisterGetBoardBySlugRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/boards/by_slug/{slug}", r.HandleGetBoardBySlug,
		route.WithResponse(http.StatusOK, &BoardOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The board")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Board does not exist in this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a board by slug")),
		route.WithScope("tasks:read"),
	)
}
