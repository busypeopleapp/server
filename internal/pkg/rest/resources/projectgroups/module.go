// Package projectgroups handles the project group resources of the REST
// server.
package projectgroups

import (
	"context"
	"errors"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	projectsResource "busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// ResourceID is the REST resource identifier for project groups.
	ResourceID = "project-groups"

	// projectsPage is the page size used to read every project of a group.
	projectsPage = 100
)

// Module is the fx module for the project groups resource.
var Module = fx.Module("rest/routes/projectgroups",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the project groups REST handlers.
type Resources struct {
	logger   *zap.Logger
	projects Projects
}

// New creates a new Resources instance.
func New(projects Projects, logger *zap.Logger) *Resources {
	return &Resources{
		logger:   log.ComponentLogger(logger, "rest", "routes", "projectgroups"),
		projects: projects,
	}
}

// registerRoutes registers the project group routes on the REST server.
//
// Literal paths and deeper templates come before the bare `/{id}` ones, so
// that OPTIONS preflights bind to the right template (see the projects
// resource).
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterGetBySlugRoute(server)

	r.RegisterGetMembersRoute(server)
	r.RegisterPutMemberRoute(server)
	r.RegisterDeleteMemberRoute(server)
	r.RegisterPutAdminRoute(server)
	r.RegisterDeleteAdminRoute(server)
	r.RegisterLabelsRoutes(server)
	r.RegisterTaskStatusesRoutes(server)

	r.RegisterGetByIDRoute(server)
	r.RegisterPatchIDRoute(server)
	r.RegisterDeleteIDRoute(server)
}

// actor returns the caller as an actor of the projects service.
func actor(ws wsPkg.Workspace, user types.IDV7) module.Actor {
	return module.Actor{User: user, Workspace: ws}
}

// loadGroup reads a group of `workspace` as the caller sees it: a group of
// another workspace is missing, as a private one hidden from them.
func (r *Resources) loadGroup(
	ctx context.Context,
	id, workspace types.IDV7,
	caller module.Actor,
) (module.ProjectGroup, *resterrors.Error) {
	g, err := r.projects.GetGroup(ctx, id, caller)
	if err == nil && g.Workspace != workspace {
		err = module.ErrNoSuchGroup
	}
	if err != nil {
		return module.ProjectGroup{}, r.groupError(ctx, err)
	}
	return g, nil
}

// requireManagedGroup checks the group is one of `workspace` the caller sees
// and may manage.
func (r *Resources) requireManagedGroup(
	ctx context.Context,
	id, workspace types.IDV7,
	caller module.Actor,
) *resterrors.Error {
	g, restErr := r.loadGroup(ctx, id, workspace, caller)
	if restErr == nil && !g.CanManage {
		restErr = r.groupError(ctx, module.ErrNotGroupAdmin)
	}
	return restErr
}

// groupWithProjects returns the output of a group with every project of it
// the caller sees.
func (r *Resources) groupWithProjects(
	ctx context.Context,
	g module.ProjectGroup,
	caller module.Actor,
	archived string,
) (ProjectGroupWithProjectsOutput, error) {
	wsAdmin := false
	if caller.Workspace != nil {
		var err error
		if wsAdmin, err = caller.Workspace.IsAdmin(ctx, caller.User); err != nil {
			return ProjectGroupWithProjectsOutput{}, err
		}
	}
	params := module.ListParams{
		Workspace:              g.Workspace,
		Limit:                  projectsPage,
		Caller:                 caller.User,
		CallerIsWorkspaceAdmin: wsAdmin,
		Group:                  &g.ID,
		Archived:               module.ArchivedFilter(archived),
	}
	// The caller sees the group: its projects name it in full.
	groups := map[types.IDV7]module.GroupRef{g.ID: {
		ID: g.ID, Name: g.Name, Slug: g.Slug, LucideIcon: g.LucideIcon, Visible: true,
	}}
	out := ProjectGroupWithProjectsOutput{
		ProjectGroupOutput: NewProjectGroupOutput(g),
		Projects:           []projectsResource.ProjectOutput{},
	}
	for {
		list, total, err := r.projects.List(ctx, params)
		if err != nil {
			return ProjectGroupWithProjectsOutput{}, err
		}
		out.Projects = append(
			out.Projects,
			slicesteroid.Map(list, func(p module.Project) projectsResource.ProjectOutput {
				return projectsResource.NewProjectOutput(p, groups)
			})...)
		params.Offset += projectsPage
		if len(list) < projectsPage || int64(params.Offset) >= total {
			return out, nil
		}
	}
}

// groupError maps an error of the projects service about a group to its
// REST error.
func (r *Resources) groupError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrNoSuchGroup):
		return resterrors.NewNotFound(loc.Get("project group does not exist"))
	case errors.Is(err, module.ErrNotGroupAdmin):
		return resterrors.NewForbidden(
			loc.Get("you must be an admin of the project group or of the workspace to perform this action"),
		)
	case errors.Is(err, module.ErrInvalidGroupName):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("name", loc.Get("project group name is invalid"))
		return restErr
	case errors.Is(err, module.ErrInvalidSlug):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("slug", loc.Get("slug is not valid"))
		return restErr
	case errors.Is(err, module.ErrUsedGroupName):
		restErr := resterrors.NewConflict()
		restErr.FieldError("name", loc.Get("a project group with this name already exists in the workspace"))
		return restErr
	case errors.Is(err, module.ErrUsedGroupSlug):
		restErr := resterrors.NewConflict()
		restErr.FieldError("slug", loc.Get("a project group with this slug already exists in the workspace"))
		return restErr
	case errors.Is(err, module.ErrInvalidUser):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("user_id", loc.Get("the user is not a member of this workspace"))
		return restErr
	default:
		r.logger.Warn("project group request failed", zap.Error(err))
		return resterrors.NewServer()
	}
}
