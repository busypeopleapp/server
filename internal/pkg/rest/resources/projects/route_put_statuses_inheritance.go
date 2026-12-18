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

// HandleSwitchStatuses switches whether a project uses its group's task
// statuses, or previews the switch (`dry_run`).
func (r *Resources) HandleSwitchStatuses(ctx context.Context, in SwitchStatusesInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	user := in.User.ID()
	change, err := r.projects.SwitchStatusesInheritance(ctx, p.ID(), module.SwitchStatusesParams{
		Inherit: *in.Inherit,
		Actor:   actor(in.Workspace, user),
		DryRun:  in.DryRun,
	})
	if err != nil {
		return route.Response{}, r.accessError(ctx, err)
	}
	if !in.DryRun && change != nil {
		if p, err = r.projects.Get(ctx, p.ID()); err != nil {
			return route.Response{}, r.accessError(ctx, err)
		}
	}
	resp, err := r.projectDetailOutput(ctx, in.Workspace, &user, p)
	if err != nil {
		return route.Response{}, err
	}
	out, _ := resp.Response.(ProjectOutput)
	resp.Response = SwitchStatusesOutput{Project: out, Statuses: NewStatusesChangeOutput(change)}
	return resp, nil
}

// RegisterSwitchStatusesRoute registers PUT /{id}/statuses-inheritance.
func (r *Resources) RegisterSwitchStatusesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/{id}/statuses-inheritance",
		r.HandleSwitchStatuses,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&SwitchStatusesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project, and what the switch does to its task statuses"),
		),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not an admin of the project and of its group, nor a workspace admin")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project does not exist")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The project is archived (ProjectArchived), or in no group (ProjectNotInGroup)",
			),
		),
		route.WithScope("tasks:write"),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Switch the inheritance of task statuses")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Switch whether a project in a group uses its group's task statuses. Switched off (inherit false), the project keeps a copy of the group's statuses and their logic as its own: its tasks and boards move to the copies, no task changes status. Switched on (inherit true), its statuses are deleted and it uses the group's: its tasks in one of them go back to todo (done and archived ones keep their state), its boards naming statuses show every status. Allowed to workspace admins, and to the admins of the project who are also admins of its group. An archived project does not switch. With dry_run, nothing changes: the answer tells what the switch would do. A switch to what the project already uses changes nothing (statuses null).",
		)),
	)
}
