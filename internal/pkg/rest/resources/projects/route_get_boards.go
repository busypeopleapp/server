package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetBoards lists the boards of a project visible to the caller:
// their own plus the shared ones, sorted by name. Any workspace member
// can, unless the project is private.
func (r *Resources) HandleGetBoards(ctx context.Context, in GetBoardsInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}

	boards, total, err := r.projects.ListBoards(ctx, module.ListBoardsParams{
		Project: in.ID,
		Viewer:  in.User.ID(),
		Limit:   in.Limit(),
		Offset:  in.Offset(),
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list boards: %w", err)
	}

	list, errOut := r.boardOutputs(ctx, p, boards...)
	if errOut != nil {
		return route.Response{}, errOut
	}
	resp, restErr := route.MakePaginatedResponse(ctx, BoardsOutput{List: list}, int64(len(list)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetBoardsRoute registers GET /{id}/boards.
func (r *Resources) RegisterGetBoardsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/boards", r.HandleGetBoards,
		route.WithPagination(),
		route.WithPaginatedResponse(&BoardsOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Boards of the project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project boards")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Returns the caller's own boards and the shared boards of the project, sorted by name")),
		route.WithScope("tasks:read"),
	)
}
