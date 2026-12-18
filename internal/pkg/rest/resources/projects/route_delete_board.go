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

// HandleDeleteBoard deletes a board: its owner, or a project /
// workspace admin once the board has no owner. Registered via
// [rest.AddNoOutputRoute]: the success response is `204 No Content`.
func (r *Resources) HandleDeleteBoard(ctx context.Context, in DeleteBoardInput) (http.Header, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}
	b, restErr := r.loadBoardInProject(ctx, in.BoardID, in.ID)
	if restErr != nil {
		return nil, restErr
	}
	admin, restErr := r.isProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID())
	if restErr != nil {
		return nil, restErr
	}
	if !canManageBoard(b, in.User.ID(), admin) {
		return nil, resterrors.NewForbidden(loc.Get("only the board owner can delete this board"))
	}

	err := r.projects.DeleteBoard(ctx, in.BoardID)
	switch {
	case errors.Is(err, module.ErrNoSuchBoard):
		return nil, resterrors.NewNotFound(loc.Get("board does not exist"))
	case err != nil:
		return nil, fmt.Errorf("failed to delete board: %w", err)
	}
	return nil, nil
}

// RegisterDeleteBoardRoute registers DELETE /{id}/boards/{board_id}.
func (r *Resources) RegisterDeleteBoardRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/boards/{board_id}", r.HandleDeleteBoard,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a board")),
	)
}
