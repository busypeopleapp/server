package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetBoard returns one board. Anyone who can see the project reads
// its shared boards and their own; project members and workspace admins
// read any board of the project, shared or not.
func (r *Resources) HandleGetBoard(ctx context.Context, in GetBoardInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	b, restErr := r.loadBoardInProject(ctx, in.BoardID, in.ID)
	if restErr != nil {
		return route.Response{}, restErr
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

// RegisterGetBoardRoute registers GET /{id}/boards/{board_id}.
func (r *Resources) RegisterGetBoardRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/boards/{board_id}", r.HandleGetBoard,
		route.WithResponse(http.StatusOK, &BoardOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The board")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Board does not exist in this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a board")),
		route.WithScope("tasks:read"),
	)
}
