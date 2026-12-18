package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/labels"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchBoard partially updates a board.
//
// Permissions: `shared` may only be changed by a project / workspace
// admin, on any board of the project. `slug` may be changed by the
// board's owner or by an admin. The other fields may be changed by the
// board's owner, or by an admin once the board has no owner.
func (r *Resources) HandlePatchBoard(ctx context.Context, in PatchBoardInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	b, restErr := r.loadBoardInProject(ctx, in.BoardID, in.ID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	admin, restErr := r.isProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID())
	if restErr != nil {
		return route.Response{}, restErr
	}

	if in.Shared != nil && !admin {
		return route.Response{}, resterrors.NewForbidden(
			loc.Get("only a project admin or a workspace admin can share a board"))
	}
	editsDefinition := in.Name != nil || in.Statuses != nil || in.Assignees != nil ||
		in.IncludeArchived != nil || in.IncludeCompleted != nil || in.IncludeTodo != nil || in.Milestones != nil ||
		in.Sprints != nil || in.CurrentSprint != nil || in.Labels != nil
	if editsDefinition && !canManageBoard(b, in.User.ID(), admin) {
		return route.Response{}, resterrors.NewForbidden(
			loc.Get("only the board owner can edit this board"))
	}
	isOwner := b.Owner.Valid && b.Owner.IDV7 == in.User.ID()
	if in.Slug != nil && !isOwner && !admin {
		return route.Response{}, resterrors.NewForbidden(
			loc.Get("only the board owner or an admin can change the board slug"))
	}

	var filter types.Patch[labels.Filter]
	if in.Labels != nil {
		f, errFilter := labelsrest.Filter(*in.Labels, nil, nil, r.categoriesOf(ctx, in.ID))
		if errFilter != nil {
			return route.Response{}, labelsrest.Error(ctx, errFilter)
		}
		filter = types.Patch[labels.Filter]{Set: true, Value: f}
	}
	updated, err := r.projects.UpdateBoard(ctx, in.BoardID, module.UpdateBoardParams{
		Name:             in.Name,
		Slug:             in.Slug,
		Shared:           in.Shared,
		Statuses:         in.Statuses,
		Assignees:        in.Assignees,
		Milestones:       in.Milestones,
		Sprints:          in.Sprints,
		CurrentSprint:    in.CurrentSprint,
		Labels:           filter,
		IncludeArchived:  in.IncludeArchived,
		IncludeCompleted: in.IncludeCompleted,
		IncludeTodo:      in.IncludeTodo,
	})
	if restErr = boardWriteError(ctx, err); restErr != nil {
		return route.Response{}, restErr
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to update board: %w", err)
	}
	out, errOut := r.boardOutputs(ctx, p, updated)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusOK, Response: out[0]}, nil
}

// RegisterPatchBoardRoute registers PATCH /{id}/boards/{board_id}.
func (r *Resources) RegisterPatchBoardRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/boards/{board_id}", r.HandlePatchBoard,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &BoardOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated board")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Board does not exist in this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a board")),
	)
}
