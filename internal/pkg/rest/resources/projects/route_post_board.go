package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostBoard creates a board owned by the caller. Project member /
// workspace admin gate; creating it already shared requires a project
// or workspace admin.
func (r *Resources) HandlePostBoard(ctx context.Context, in PostBoardInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	if in.Shared {
		var admin bool
		if admin, restErr = r.isProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
			return route.Response{}, restErr
		}
		if !admin {
			return route.Response{}, resterrors.NewForbidden(
				loc.Get("only a project admin or a workspace admin can share a board"))
		}
	}

	filter, err := labelsrest.Filter(in.Labels, nil, nil, r.categoriesOf(ctx, in.ID))
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	b, err := r.projects.CreateBoard(ctx, module.CreateBoardParams{
		Project:          in.ID,
		Owner:            in.User.ID(),
		Name:             in.Name,
		Shared:           in.Shared,
		Statuses:         in.Statuses,
		Assignees:        in.Assignees,
		Milestones:       in.Milestones,
		Sprints:          in.Sprints,
		CurrentSprint:    in.CurrentSprint,
		Labels:           filter,
		IncludeArchived:  in.IncludeArchived,
		IncludeCompleted: in.IncludeCompleted,
		IncludeTodo:      in.IncludeTodo == nil || *in.IncludeTodo,
	})
	if restErr = boardWriteError(ctx, err); restErr != nil {
		return route.Response{}, restErr
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create board: %w", err)
	}
	out, errOut := r.boardOutputs(ctx, p, b)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out[0]}, nil
}

// RegisterPostBoardRoute registers POST /{id}/boards.
func (r *Resources) RegisterPostBoardRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/boards", r.HandlePostBoard,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &BoardOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created board")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a board")),
	)
}

// boardWriteError maps the validation errors of a board create or
// update to REST errors; nil for any other error.
func boardWriteError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrInvalidBoardName):
		return resterrors.NewInvalidRequest(loc.Get("invalid board name"))
	case errors.Is(err, module.ErrInvalidBoardStatus):
		return resterrors.NewInvalidRequest(loc.Get("statuses contain an id that is not a status of this project"))
	case errors.Is(err, module.ErrInvalidBoardAssignee):
		return resterrors.NewInvalidRequest(loc.Get("assignees contain a user who is not a member of this project"))
	case errors.Is(err, module.ErrInvalidBoardSlug):
		return resterrors.NewInvalidRequest(
			loc.Get("invalid board slug: use lowercase letters, digits and single hyphens"))
	case errors.Is(err, module.ErrUsedBoardSlug):
		return resterrors.NewConflict(loc.Get("board slug already used in this project"))
	case errors.Is(err, module.ErrInvalidBoardMilestone):
		return resterrors.NewInvalidRequest(loc.Get("milestones contain an id that is not a milestone of this project"))
	case errors.Is(err, module.ErrMilestonesDisabled):
		return resterrors.NewConflict(loc.Get("milestones are disabled for this project"))
	case errors.Is(err, module.ErrNoSuchBoard):
		return resterrors.NewNotFound(loc.Get("board does not exist"))
	}
	return sprintLinkError(ctx, err)
}
