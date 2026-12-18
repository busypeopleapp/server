package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// The resources the pages to read first of groups, projects and Home are
// served under: they share the pages' output.
const (
	workspacesResourceID = "workspaces"
	projectsResourceID   = "projects"
	homeResourceID       = "home"
)

// HandleGetGroupStartHere lists the pages a group's members read first that
// the caller can open; with `all`, every pinned page, for workspace admins.
func (r *Resources) HandleGetGroupStartHere(ctx context.Context, in GroupStartHereInput) (route.Response, error) {
	team, viewer, err := r.groupStartHere(ctx, in.AuthenticatedWorkspaceUser, in.GroupID, in.All)
	if err != nil {
		return route.Response{}, err
	}
	return r.teamStartHere(ctx, in.WorkspaceID, team, viewer, in.All)
}

// HandlePutGroupStartHere pins a page for a group, last. Workspace admins
// only.
func (r *Resources) HandlePutGroupStartHere(ctx context.Context, in GroupStartHereDocumentInput) (http.Header, error) {
	team, _, err := r.groupStartHere(ctx, in.AuthenticatedWorkspaceUser, in.GroupID, true)
	if err != nil {
		return nil, err
	}
	if err = r.documents.PinTeamStartHere(ctx, in.WorkspaceID, team, in.DocumentID, in.Session.User); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandleDeleteGroupStartHere unpins a page for a group. Workspace admins
// only.
func (r *Resources) HandleDeleteGroupStartHere(
	ctx context.Context,
	in GroupStartHereDocumentInput,
) (http.Header, error) {
	team, _, err := r.groupStartHere(ctx, in.AuthenticatedWorkspaceUser, in.GroupID, true)
	if err != nil {
		return nil, err
	}
	if err = r.documents.UnpinTeamStartHere(ctx, team, in.DocumentID); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandlePutGroupStartHereOrder orders the pages pinned for a group.
// Workspace admins only.
func (r *Resources) HandlePutGroupStartHereOrder(
	ctx context.Context,
	in GroupStartHereOrderInput,
) (http.Header, error) {
	team, _, err := r.groupStartHere(ctx, in.AuthenticatedWorkspaceUser, in.GroupID, true)
	if err != nil {
		return nil, err
	}
	if err = r.documents.OrderTeamStartHere(ctx, team, in.IDs); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandleGetProjectStartHere lists the pages a project's members read first
// that the caller can open; with `all`, every pinned page, for project and
// workspace admins.
func (r *Resources) HandleGetProjectStartHere(ctx context.Context, in ProjectStartHereInput) (route.Response, error) {
	team, viewer, err := r.projectStartHere(ctx, in.AuthenticatedWorkspaceUser, in.ProjectID, in.All)
	if err != nil {
		return route.Response{}, err
	}
	return r.teamStartHere(ctx, in.WorkspaceID, team, viewer, in.All)
}

// HandlePutProjectStartHere pins a page for a project, last. Project and
// workspace admins only.
func (r *Resources) HandlePutProjectStartHere(
	ctx context.Context,
	in ProjectStartHereDocumentInput,
) (http.Header, error) {
	team, _, err := r.projectStartHere(ctx, in.AuthenticatedWorkspaceUser, in.ProjectID, true)
	if err != nil {
		return nil, err
	}
	if err = r.documents.PinTeamStartHere(ctx, in.WorkspaceID, team, in.DocumentID, in.Session.User); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandleDeleteProjectStartHere unpins a page for a project. Project and
// workspace admins only.
func (r *Resources) HandleDeleteProjectStartHere(
	ctx context.Context,
	in ProjectStartHereDocumentInput,
) (http.Header, error) {
	team, _, err := r.projectStartHere(ctx, in.AuthenticatedWorkspaceUser, in.ProjectID, true)
	if err != nil {
		return nil, err
	}
	if err = r.documents.UnpinTeamStartHere(ctx, team, in.DocumentID); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandlePutProjectStartHereOrder orders the pages pinned for a project.
// Project and workspace admins only.
func (r *Resources) HandlePutProjectStartHereOrder(
	ctx context.Context,
	in ProjectStartHereOrderInput,
) (http.Header, error) {
	team, _, err := r.projectStartHere(ctx, in.AuthenticatedWorkspaceUser, in.ProjectID, true)
	if err != nil {
		return nil, err
	}
	if err = r.documents.OrderTeamStartHere(ctx, team, in.IDs); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandleGetHomeStartHere lists what the caller reads first: the
// workspace's pages, then their groups', then their projects'. Empty when
// documents are off.
func (r *Resources) HandleGetHomeStartHere(ctx context.Context, in HomeStartHereInput) (route.Response, error) {
	out := HomeStartHereOutput{List: []HomeStartHerePageOutput{}}
	if err := r.documents.RequireEnabled(ctx, in.WorkspaceID); errors.Is(err, docsModule.ErrDisabled) {
		return route.Response{StatusCode: http.StatusOK, Response: out}, nil
	} else if err != nil {
		return route.Response{}, err
	}
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	home, err := r.documents.HomeStartHere(ctx, in.WorkspaceID, viewer)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	pages := make([]docsModule.StartHerePage, 0, len(home))
	for _, p := range home {
		pages = append(pages, p.StartHerePage)
	}
	list, err := r.startHereOutput(ctx, in.WorkspaceID, viewer, pages)
	if err != nil {
		return route.Response{}, err
	}
	out.List = make([]HomeStartHerePageOutput, 0, len(home))
	for k, p := range home {
		from := make([]StartHereFromOutput, 0, len(p.From))
		for _, f := range p.From {
			o := StartHereFromOutput{Kind: string(f.Kind)}
			if f.Kind != docsModule.StartHereFromWorkspace {
				o.ID, o.Name, o.Slug = new(f.ID), f.Name, f.Slug
			}
			from = append(from, o)
		}
		out.List = append(out.List, HomeStartHerePageOutput{StartHerePageOutput: list.List[k], From: from})
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterTeamStartHereRoutes registers the pages to read first of the
// groups (/workspaces/groups/...), of the projects (/projects/{id}/...) and
// of Home (/home/start-here).
func (r *Resources) RegisterTeamStartHereRoutes(s *rest.Server) {
	r.registerGroupStartHereRoutes(s)
	r.registerProjectStartHereRoutes(s)
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		homeResourceID,
		http.MethodGet,
		"/start-here",
		r.HandleGetHomeStartHere,
		route.WithResponse(
			http.StatusOK,
			&HomeStartHereOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "What the caller reads first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List what I read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the pages the caller reads first: the workspace's, then those of each group they are in (by name), then those of each of their projects that is not archived (by name), each list in its order. A page in several lists comes once, at its first place, with every list in from. Only pages the caller can open, not trashed; at most 100. Empty when documents are off.",
		)),
	)
}

// registerGroupStartHereRoutes registers the routes of the pages a group's
// members read first.
//
//nolint:dupl // mirror of the project routes: the input generator reads each route call literally.
func (r *Resources) registerGroupStartHereRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		workspacesResourceID,
		http.MethodGet,
		"/groups/{group_id}/start-here",
		r.HandleGetGroupStartHere,
		route.WithResponse(
			http.StatusOK,
			&StartHereOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The group's pinned pages"),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such group in the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a group's pages to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the pages pinned for the group's members that the caller can open, not trashed, in pin order, each with its labels. Group members and workspace admins only. Workspace admins add all=true to list every pinned page, trashed or not visible to them included, with trashed set.",
		)),
	)
	rest.AddNoOutputRoute(s, workspacesResourceID, http.MethodPut, "/groups/{group_id}/start-here/order",
		r.HandlePutGroupStartHereOrder,
		route.WithDecodeBody(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Order a group's pages to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Orders the group's pinned pages: the ids given come first in this order, the others keep their order after them. Each must be pinned (trashed ones included) and given once (422 otherwise). Workspace admins only.",
		)),
	)
	rest.AddNoOutputRoute(s, workspacesResourceID, http.MethodPut, "/groups/{group_id}/start-here/{document_id}",
		r.HandlePutGroupStartHere,
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such group, or no such page in the workspace, or a trashed one")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Pin a page for a group")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Pins a page for the group's members to read first, last; a page pinned already stays where it is. Pages only: 422 for a task or milestone description. 50 pages a group at most (422 beyond). Workspace admins only.",
		)),
	)
	rest.AddNoOutputRoute(s, workspacesResourceID, http.MethodDelete, "/groups/{group_id}/start-here/{document_id}",
		r.HandleDeleteGroupStartHere,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unpin a page for a group")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Unpins a page of the group's list; nothing happens when it is not pinned. Workspace admins only.",
		)),
	)
}

// registerProjectStartHereRoutes registers the routes of the pages a
// project's members read first.
//
//nolint:dupl // mirror of the group routes: the input generator reads each route call literally.
func (r *Resources) registerProjectStartHereRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		projectsResourceID,
		http.MethodGet,
		"/{id}/start-here",
		r.HandleGetProjectStartHere,
		route.WithResponse(
			http.StatusOK,
			&StartHereOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project's pinned pages"),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a project's pages to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the pages pinned for the project's members that the caller can open, not trashed, in pin order, each with its labels. Project members and workspace admins only. Project and workspace admins add all=true to list every pinned page, trashed or not visible to them included, with trashed set.",
		)),
	)
	rest.AddNoOutputRoute(s, projectsResourceID, http.MethodPut, "/{id}/start-here/order",
		r.HandlePutProjectStartHereOrder,
		route.WithDecodeBody(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Order a project's pages to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Orders the project's pinned pages: the ids given come first in this order, the others keep their order after them. Each must be pinned (trashed ones included) and given once (422 otherwise). Project and workspace admins only.",
		)),
	)
	rest.AddNoOutputRoute(s, projectsResourceID, http.MethodPut, "/{id}/start-here/{document_id}",
		r.HandlePutProjectStartHere,
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such project, or no such page in the workspace, or a trashed one")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Pin a page for a project")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Pins a page for the project's members to read first, last; a page pinned already stays where it is. Pages only: 422 for a task or milestone description. 50 pages a project at most (422 beyond). Project and workspace admins only.",
		)),
	)
	rest.AddNoOutputRoute(s, projectsResourceID, http.MethodDelete, "/{id}/start-here/{document_id}",
		r.HandleDeleteProjectStartHere,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unpin a page for a project")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Unpins a page of the project's list; nothing happens when it is not pinned. Project and workspace admins only.",
		)),
	)
}

// teamStartHere is the output of a group's or a project's pages to read
// first: those the viewer can open, or, with `all`, every one.
func (r *Resources) teamStartHere(
	ctx context.Context,
	ws types.IDV7,
	team docsModule.StartHereTeam,
	viewer docsModule.Viewer,
	all bool,
) (route.Response, error) {
	var (
		pages []docsModule.StartHerePage
		err   error
	)
	if all {
		pages, err = r.documents.TeamStartHereAll(ctx, team)
	} else {
		pages, err = r.documents.TeamStartHere(ctx, ws, team, viewer)
	}
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out, err := r.startHereOutput(ctx, ws, viewer, pages)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// groupStartHere checks the caller reaches the pages a group of the
// workspace reads first: its members and the workspace admins read them,
// the workspace admins manage them.
func (r *Resources) groupStartHere(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	group types.IDV7,
	manage bool,
) (docsModule.StartHereTeam, docsModule.Viewer, error) {
	loc := locale.Get(ctx)
	if err := r.requireBase(ctx, in); err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, err
	}
	viewer, err := r.viewer(ctx, in)
	if err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, err
	}
	if _, err = r.groups.Get(ctx, in.WorkspaceID, group); errors.Is(err, groups.ErrNoSuchGroup) {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, resterrors.NewNotFound(loc.Get("no such group"))
	} else if err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, fmt.Errorf("failed to get group: %w", err)
	}
	team := docsModule.GroupStartHere(group)
	if viewer.Admin {
		return team, viewer, nil
	}
	if manage {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, resterrors.NewForbidden(
			loc.Get("only a workspace admin can manage a group's pages to read first"))
	}
	mine, err := r.groups.UserGroups(ctx, in.WorkspaceID, viewer.User)
	if err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, fmt.Errorf(
			"failed to list the caller's groups: %w",
			err,
		)
	}
	if !slices.Contains(mine, group) {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, resterrors.NewForbidden(
			loc.Get("only the group's members read its pages to read first"))
	}
	return team, viewer, nil
}

// projectStartHere checks the caller reaches the pages a project of the
// workspace reads first: its members and the workspace admins read them,
// its admins and the workspace admins manage them. A private project is
// not found for those who are not its members.
func (r *Resources) projectStartHere(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	project types.IDV7,
	manage bool,
) (docsModule.StartHereTeam, docsModule.Viewer, error) {
	loc := locale.Get(ctx)
	if err := r.requireBase(ctx, in); err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, err
	}
	viewer, err := r.viewer(ctx, in)
	if err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, err
	}
	notFound := resterrors.NewNotFound(loc.Get("project does not exist"))
	p, err := r.projects.Get(ctx, project)
	if errors.Is(err, projects.ErrNoSuchProject) || (err == nil && p.Workspace() != in.WorkspaceID) {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, notFound
	} else if err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, fmt.Errorf("failed to get project: %w", err)
	}
	team := docsModule.ProjectStartHere(project)
	if viewer.Admin {
		return team, viewer, nil
	}
	infos, err := p.GetMemberInfos(ctx, viewer.User)
	if err != nil {
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, fmt.Errorf(
			"failed to read the caller's membership: %w",
			err,
		)
	}
	switch {
	case !infos.Member && p.Private():
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, notFound
	case manage && (!infos.Member || !infos.Admin):
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, resterrors.NewForbidden(
			loc.Get("only a project or workspace admin can manage the project's pages to read first"))
	case !infos.Member:
		return docsModule.StartHereTeam{}, docsModule.Viewer{}, resterrors.NewForbidden(
			loc.Get("only the project's members read its pages to read first"))
	}
	return team, viewer, nil
}
