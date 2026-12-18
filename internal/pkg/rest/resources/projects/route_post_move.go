package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleMove moves a project to another project group, or out of any, or
// previews the move (`dry_run`).
func (r *Resources) HandleMove(ctx context.Context, in MoveInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	user := in.User.ID()
	preview, err := r.projects.MoveToGroup(ctx, p.ID(), module.MoveParams{
		Group:  in.Group,
		Actor:  actor(in.Workspace, user),
		DryRun: in.DryRun,
	})
	if err != nil {
		return route.Response{}, r.accessError(ctx, err)
	}
	if !in.DryRun {
		if p, err = r.projects.Get(ctx, p.ID()); err != nil {
			return route.Response{}, r.accessError(ctx, err)
		}
	}
	resp, err := r.projectDetailOutput(ctx, in.Workspace, &user, p)
	if err != nil {
		return route.Response{}, err
	}
	out, _ := resp.Response.(ProjectOutput)
	resp.Response = NewMoveOutput(out, preview)
	return resp, nil
}

// RegisterMoveRoute registers POST /{id}/move.
func (r *Resources) RegisterMoveRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/{id}/move",
		r.HandleMove,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&MoveOutput{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The project, the members the move changes, and what happens to the labels it uses",
			),
		),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not an admin of the project and of its groups, nor a workspace admin")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project or the target project group does not exist")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The project is archived, or its labels conflict with the target group's (ProjectMoveConflicts, listing every conflict)",
			),
		),
		route.WithScope("tasks:write"),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Move project to a group")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Move a project to another project group, or out of its group with a null group. The project's own members stay; those of its current group leave it and those of the target group join it. Allowed to workspace admins, and to the admins of the project who are also admins of its current group, if any, and of the target group, if any. An archived project does not move. With dry_run, nothing changes: the answer tells what the move would change. Moving a project to its own group changes nothing. Each label category of the group left that the project's tasks or boards use goes to the target group's category of the same name, or is copied into the project with all its values; the tasks, board filters and label activities follow. A move with label conflicts is refused with every conflict listed; a dry run lists them too.",
		)),
	)
}
