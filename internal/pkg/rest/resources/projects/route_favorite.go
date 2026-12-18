package projects

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutFavorite adds a project to the caller's favorites. Project
// members only.
func (r *Resources) HandlePutFavorite(ctx context.Context, in FavoriteInput) (http.Header, error) {
	return r.changeFavorite(ctx, in, func(ctx context.Context, project, user types.IDV7) error {
		return r.projects.AddFavorite(ctx, project, user)
	})
}

// HandleDeleteFavorite removes a project from the caller's favorites.
// Project members only.
func (r *Resources) HandleDeleteFavorite(ctx context.Context, in FavoriteInput) (http.Header, error) {
	return r.changeFavorite(ctx, in, func(ctx context.Context, project, user types.IDV7) error {
		return r.projects.RemoveFavorite(ctx, project, user)
	})
}

// RegisterFavoriteRoutes registers PUT and DELETE /{id}/favorite.
func (r *Resources) RegisterFavoriteRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{id}/favorite", r.HandlePutFavorite,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project is one of the caller's favorites")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the project")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The project is archived (ProjectArchived), or the caller already has 5 favorites in its group (ProjectFavoritesLimitReached)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a project to my favorites")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Add a project to the caller's favorites, listed first in GET /projects/my. Members of the project only. At most 5 favorites per project group, and 5 among the projects in no group; a favorite moved to a full group is kept. Adding a favorite again does nothing. Archiving a project removes it from everyone's favorites.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/favorite", r.HandleDeleteFavorite,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project is not one of the caller's favorites")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the project")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project is archived (ProjectArchived)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a project from my favorites")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Remove a project from the caller's favorites. Members of the project only. Removing a project that is not a favorite does nothing.",
		)),
	)
}

// changeFavorite is the shared body of adding and removing a favorite: a
// private project the caller may not see answers 404.
func (r *Resources) changeFavorite(
	ctx context.Context,
	in FavoriteInput,
	change func(ctx context.Context, project, user types.IDV7) error,
) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}
	user := in.User.ID()
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, &user); restErr != nil {
		return nil, restErr
	}
	err := change(ctx, in.ID, user)
	if errors.Is(err, module.ErrNotProjectMember) {
		// Workspace admins are refused too, unlike for other changes.
		return nil, resterrors.NewForbidden(
			locale.Get(ctx).Get("you must be a member of the project to add it to your favorites or remove it"),
		)
	}
	if restErr = r.accessError(ctx, err); restErr != nil {
		return nil, restErr
	}
	return nil, nil //nolint:nilnil // No header to add.
}
