package projects

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost handles creating a new project in the session workspace.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	loc := locale.Get(ctx)

	if dup := slicesteroid.Intersection(in.Admins, in.Members); len(dup) > 0 {
		// The domain layer would happily de-dupe (admin wins) but the
		// contract here is stricter: a client must not list the same
		// user in both lists. Reject explicitly so the caller can fix
		// its payload rather than relying on silent precedence rules.
		// Sort by string form so the error detail is stable across runs
		// regardless of input ordering — slicesteroid.Intersection is
		// constrained to `comparable`, which doesn't imply ordering.
		sort.Slice(dup, func(i, j int) bool { return dup[i].String() < dup[j].String() })
		restErr := resterrors.NewInvalidRequest(slicesteroid.CSV(dup))
		restErr.FieldError(
			"members",
			loc.Get("a user cannot appear in both admins and members"),
		)
		return route.Response{}, restErr
	}

	sprints, restErr := sprintSettingsParams(
		ctx,
		&in.SprintsEnabled,
		&in.SprintStartDay,
		in.SprintLengthDays,
		&in.SprintBeginDate,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}

	p, err := r.projects.Create(ctx, module.CreateParams{
		Name:              in.Name,
		Workspace:         in.WorkspaceID,
		Description:       in.Description,
		LucideIcon:        in.LucideIcon,
		Private:           in.Private,
		Group:             in.Group,
		Creator:           creator(ctx, in.Workspace),
		MilestonesEnabled: in.MilestonesEnabled,
		Sprints:           sprints,
		Admins:            in.Admins,
		Members:           in.Members,
		Actor:             authctx.GetUserID(ctx),
		Locale:            loc,
	})

	switch {
	case projectSprintSettingsError(ctx, err) != nil:
		restErr = projectSprintSettingsError(ctx, err)
	case errors.Is(err, module.ErrInvalidName):
		restErr = resterrors.NewInvalidRequest()
		restErr.FieldError("name", loc.Get("project name is invalid"))
	case errors.Is(err, module.ErrUsedName):
		restErr = resterrors.NewConflict()
		restErr.FieldError("name", loc.Get("a project with this name already exists in the workspace"))
	case errors.Is(err, module.ErrInvalidUser):
		// Surface the offending IDs from the wrapped error message so
		// the client can highlight which users it tried to add.
		restErr = resterrors.NewInvalidRequest(err.Error())
		restErr.FieldError("members", loc.Get("one or more users are not members of this workspace"))
	case errors.Is(err, module.ErrQuota):
		restErr = resterrors.NewPlanQuota()
	case errors.Is(err, module.ErrInvalidWorkspace):
		restErr = resterrors.NewNotFound(loc.Get("workspace does not exist"))
	case errors.Is(err, module.ErrNotWorkspaceAdmin):
		restErr = resterrors.NewForbidden(
			loc.Get("only workspace admins may create a project outside a project group"),
		)
	case errors.Is(err, module.ErrNoSuchGroup), errors.Is(err, module.ErrNotGroupAdmin):
		restErr = r.accessError(ctx, err)
	case err != nil:
		r.logger.Warn("failed to create project", zap.Error(err))
		restErr = resterrors.NewServer()
	}
	if restErr != nil {
		return route.Response{}, restErr
	}

	return r.projectOutput(ctx, in.Workspace, authctx.GetUserID(ctx), p, http.StatusCreated)
}

// RegisterPostRoute registers the POST route on the REST server.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&ProjectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created project information"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A project with this name already exists in the workspace"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Workspace project quota reached, or the caller may not create the project: outside a group, workspace admins only; in a group, its admins and workspace admins",
			),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project group does not exist in the workspace"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "One or more admins/members are not members of the workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create project")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Create a new project in the session workspace, or in one of its project groups (group): the project then has the group's members, admins and label categories. Outside a group, only workspace admins may create a project; in a group, the group's admins and workspace admins. The workspace's project quota applies either way.",
			),
		),
	)
}

// creator is the caller creating a project, checked by the projects
// service.
func creator(ctx context.Context, ws wsPkg.Workspace) *module.Actor {
	out := &module.Actor{Workspace: ws}
	if user := authctx.GetUserID(ctx); user != nil {
		out.User = *user
	}
	return out
}
