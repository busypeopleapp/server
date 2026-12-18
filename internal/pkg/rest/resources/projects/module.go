// Package projects handles project related resources for the Rest server.
package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/log"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// ResourceID is the REST resource identifier for projects.
	ResourceID = "projects"

	// groupNone is the `group` filter of the projects in no group.
	groupNone = "none"
)

// Module is the fx module for the projects resource.
var Module = fx.Module("rest/routes/projects",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*module.Instance),
			new(*docsModule.Instance),
			new(*viaapprest.Resolver),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the projects REST resource handlers.
type Resources struct {
	apps      Apps
	db        db.Handler
	documents Documents
	logger    *zap.Logger
	projects  Projects
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	projects Projects,
	documents Documents,
	apps Apps,
	database db.Handler,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		apps:      apps,
		db:        database,
		documents: documents,
		logger:    log.ComponentLogger(logger, "rest", "routes", "projects"),
		projects:  projects,
	}
}

// registerRoutes registers all project routes on the REST server.
//
// Registration order matters: gorilla/mux dispatches OPTIONS preflights to
// the first registered route whose path template matches. The literal `/my`
// path MUST be registered before the `/{id}` wildcard, otherwise a preflight
// for GET /projects/my matches the {id} route and reports the wrong allowed
// methods. The `/{id}/members` template is more specific than `/{id}` and
// must also come first so its preflight binds to the correct method set.
func registerRoutes(r *Resources, server *rest.Server) {
	// Literal paths first, so OPTIONS preflights bind to the right template.
	r.RegisterGetRoute(server)
	r.RegisterGetMyRoute(server)
	r.RegisterGetBySlugRoute(server)
	r.RegisterGetTaskByNumberRoute(server)
	r.RegisterGetMyTasksRoute(server)
	r.RegisterSearchTasksRoute(server)
	r.RegisterPostRoute(server)

	// More-specific wildcard paths before bare `/{id}`.
	r.RegisterGetActivitiesRoute(server)
	r.RegisterGetActivitiesCountRoute(server)
	r.RegisterGetMembersRoute(server)
	r.RegisterPutMemberRoute(server)
	r.RegisterDeleteMemberRoute(server)
	r.RegisterPutAdminRoute(server)
	r.RegisterDeleteAdminRoute(server)

	// Task-statuses sub-collection.
	r.RegisterGetTaskStatusesRoute(server)
	r.RegisterPostTaskStatusRoute(server)
	r.RegisterPatchTaskStatusRoute(server)
	r.RegisterDeleteTaskStatusRoute(server)

	// Tasks sub-collection. Same OPTIONS-template ordering rule:
	// `/completed`, `/archived` and `/position` literals come before bare
	// `/{task_id}` so preflights resolve correctly. The literal
	// `/tasks_batch` is registered before `/tasks/{task_id}` for the
	// same reason — and before the bare `/{id}` block at the bottom
	// of this function so the workspace-level wildcard doesn't shadow
	// the literal.
	r.RegisterPatchTasksBatchRoute(server)
	r.RegisterGetTasksRoute(server)
	r.RegisterPostTaskRoute(server)
	r.RegisterPutTaskCompletedRoute(server)
	r.RegisterPutTaskClosedRoute(server)
	r.RegisterPutTaskArchivedRoute(server)
	r.RegisterPutTaskPositionRoute(server)
	r.RegisterTaskCommentRoutes(server)
	r.RegisterGetTaskRoute(server)
	r.RegisterPatchTaskRoute(server)
	r.RegisterDeleteTaskRoute(server)

	// Boards sub-collection: the collection routes before `/{board_id}`.
	r.RegisterGetBoardsRoute(server)
	r.RegisterPostBoardRoute(server)
	r.RegisterGetBoardBySlugRoute(server)
	r.RegisterGetBoardRoute(server)
	r.RegisterPatchBoardRoute(server)
	r.RegisterDeleteBoardRoute(server)

	registerPlanningRoutes(r, server)

	// Bare `/{id}` last.
	r.RegisterGetByIDRoute(server)
	r.RegisterPatchIDRoute(server)
	r.RegisterArchiveRoutes(server)
	r.RegisterFavoriteRoutes(server)
	r.RegisterMoveRoute(server)
	r.RegisterSwitchStatusesRoute(server)
	r.RegisterDeleteIDRoute(server)
}

// registerPlanningRoutes registers the milestone and sprint routes, which
// go before the bare `/{id}` routes (see registerRoutes).
func registerPlanningRoutes(r *Resources, server *rest.Server) {
	// Milestones sub-collection: deeper paths before `/{milestone_id}`.
	r.RegisterGetMilestonesRoute(server)
	r.RegisterPostMilestoneRoute(server)
	r.RegisterPutMilestoneCompletedRoute(server)
	r.RegisterGetMilestoneRoute(server)
	r.RegisterPatchMilestoneRoute(server)
	r.RegisterDeleteMilestoneRoute(server)

	r.RegisterLabelsRoutes(server)

	// Sprints: the literal `/current/close` before `/{sprint}`.
	r.RegisterGetSprintsRoute(server)
	r.RegisterPostCloseSprintRoute(server)
	r.RegisterGetSprintRoute(server)
}

// The helpers below apply the access rules of the projects service
// (`internal/pkg/projects/access.go`) and map its errors to the REST
// errors. They take the project, task or board the handler loaded.

// loadProjectInWorkspace fetches the project and verifies it belongs
// to the given workspace. Returns NotFound to avoid leaking the
// existence of projects from other workspaces.
//
// This helper does NOT enforce the private-project visibility rule —
// callers that surface project state directly (read endpoints) must
// chain `requireProjectVisible` after it. Mutation endpoints gate on
// project/workspace admin or member status, which is strictly
// tighter than visibility, so they don't need to invoke
// `requireProjectVisible` explicitly.
func (r *Resources) loadProjectInWorkspace(
	ctx context.Context,
	id types.IDV7,
	workspace types.IDV7,
) (module.Project, *resterrors.Error) {
	p, err := r.projects.Get(ctx, id)
	if err == nil && p.Workspace() != workspace {
		err = module.ErrNoSuchProject
	}
	if err != nil {
		return nil, r.accessError(ctx, err)
	}
	return p, nil
}

// requireProjectVisible returns nil when the caller may read the project
// ([module.RequireVisible]): a hidden private project answers 404, the
// same as a missing one. `ws` may be nil: the workspace-admin escalation
// is then skipped. A nil user means "no logged-in caller", which hides
// every private project.
func (r *Resources) requireProjectVisible(
	ctx context.Context,
	ws wsPkg.Workspace,
	project module.Project,
	user *types.IDV7,
) *resterrors.Error {
	if user == nil {
		if !project.Private() {
			return nil
		}
		return r.accessError(ctx, module.ErrNoSuchProject)
	}
	return r.accessError(ctx, module.RequireVisible(ctx, project, actor(ws, *user)))
}

// requireBoardReadable lets the caller read a board of a project they
// can see ([module.RequireBoardReadable]); someone else's personal board
// answers 404 to workspace members outside the project. `ws` may be nil,
// as for [Resources.requireProjectVisible].
func (r *Resources) requireBoardReadable(
	ctx context.Context,
	ws wsPkg.Workspace,
	project module.Project,
	board module.Board,
	user types.IDV7,
) *resterrors.Error {
	return r.accessError(ctx, module.RequireBoardReadable(ctx, project, board, actor(ws, user)))
}

// loadTaskInProject loads a task and verifies it belongs to the given
// project (which itself must belong to the session workspace). Returns
// 404 to avoid leaking task existence across projects.
//
// Same caveat as `loadProjectInWorkspace`: visibility for private
// projects is NOT enforced here — read endpoints chain
// `requireProjectVisible` after this call, and mutation endpoints
// rely on their stricter member/admin gate to imply visibility.
func (r *Resources) loadTaskInProject(
	ctx context.Context,
	taskID, projectID, workspaceID types.IDV7,
) (module.Task, *resterrors.Error) {
	if _, restErr := r.loadProjectInWorkspace(ctx, projectID, workspaceID); restErr != nil {
		return module.Task{}, restErr
	}

	t, err := r.projects.GetTask(ctx, taskID)
	if err == nil && t.Project != projectID {
		err = module.ErrNoSuchTask
	}
	if err != nil {
		return module.Task{}, r.accessError(ctx, err)
	}
	return t, nil
}

// requireStatusInProject verifies a status is one of the given
// project's own: 404s for another project's, 403
// TaskStatusManagedByGroup for its group's — same cross-project
// isolation pattern as `loadProjectInWorkspace`.
func (r *Resources) requireStatusInProject(
	ctx context.Context,
	statusID, project types.IDV7,
) *resterrors.Error {
	_, err := r.projects.OwnTaskStatus(ctx, project, statusID)
	if err == nil {
		return nil
	}
	if restErr, ok := errors.AsType[*resterrors.Error](statusesrest.Error(ctx, err)); ok {
		return restErr
	}
	return r.accessError(ctx, err)
}

// statusError is the REST error of a task status change (see
// [statusesrest.Error]); another error is wrapped with `what`.
func statusError(ctx context.Context, err error, what string) error {
	if restErr, ok := errors.AsType[*resterrors.Error](statusesrest.Error(ctx, err)); ok {
		return restErr
	}
	return fmt.Errorf("%s: %w", what, err)
}

// requireProjectMembershipOrWorkspaceAdmin returns nil when the user is a
// project member (any role) or a workspace admin, and the project is not
// archived ([module.RequireMemberToChange]). Distinct from
// `requireProjectOrWorkspaceAdmin`, which gates on the PROJECT-admin role;
// this is the looser variant used by regular task CRUD.
func (r *Resources) requireProjectMembershipOrWorkspaceAdmin(
	ctx context.Context,
	ws wsPkg.Workspace,
	project module.Project,
	user types.IDV7,
) *resterrors.Error {
	return r.accessError(ctx, module.RequireMemberToChange(ctx, project, actor(ws, user)))
}

// runTaskFlagToggle is the shared body for the two PUT /completed
// and PUT /archived endpoints — load project, gate, load task,
// dispatch. The actual domain mutation differs only in which method
// is called, so it is passed as a closure.
func (r *Resources) runTaskFlagToggle(
	ctx context.Context,
	workspaceID, projectID, taskID types.IDV7,
	ws wsPkg.Workspace,
	user types.IDV7,
	wrapMsg string,
	op func(actor types.IDV7) (module.Task, error),
) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, projectID, workspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, ws, p, user); restErr != nil {
		return route.Response{}, restErr
	}
	if _, restErr = r.loadTaskInProject(ctx, taskID, projectID, workspaceID); restErr != nil {
		return route.Response{}, restErr
	}

	t, err := op(user)
	if errors.Is(err, module.ErrNoSuchTask) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("task does not exist"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("%s: %w", wrapMsg, err)
	}
	out, errOut := r.taskFamilyOutput(ctx, p, t)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// requireProjectOrWorkspaceAdmin returns nil when the user is admin of the
// project, or of the workspace owning it, and the project is not archived
// ([module.RequireAdminToChange]).
func (r *Resources) requireProjectOrWorkspaceAdmin(
	ctx context.Context,
	ws wsPkg.Workspace,
	project module.Project,
	user types.IDV7,
) *resterrors.Error {
	return r.accessError(ctx, module.RequireAdminToChange(ctx, project, actor(ws, user)))
}

// requireProjectAdminAccess is the access part of
// [Resources.requireProjectOrWorkspaceAdmin], archived or not
// ([module.RequireAdmin]): archiving and unarchiving use it.
func (r *Resources) requireProjectAdminAccess(
	ctx context.Context,
	ws wsPkg.Workspace,
	project module.Project,
	user types.IDV7,
) *resterrors.Error {
	return r.accessError(ctx, module.RequireAdmin(ctx, project, actor(ws, user)))
}

// loadBoardInProject loads a board and verifies it belongs to the given
// project. Returns 404 for a board of another project, so ids can't be
// probed across projects.
func (r *Resources) loadBoardInProject(
	ctx context.Context,
	boardID, projectID types.IDV7,
) (module.Board, *resterrors.Error) {
	b, err := r.projects.GetBoard(ctx, boardID)
	if err == nil && b.Project != projectID {
		err = module.ErrNoSuchBoard
	}
	if err != nil {
		return module.Board{}, r.accessError(ctx, err)
	}
	return b, nil
}

// isProjectOrWorkspaceAdmin reports whether the user is admin of the
// project or of the workspace owning it ([module.IsAdmin]).
func (r *Resources) isProjectOrWorkspaceAdmin(
	ctx context.Context,
	ws wsPkg.Workspace,
	project module.Project,
	user types.IDV7,
) (bool, *resterrors.Error) {
	ok, err := module.IsAdmin(ctx, project, actor(ws, user))
	if err != nil {
		return false, r.accessError(ctx, err)
	}
	return ok, nil
}

// accessError maps an error of the access rules to its REST error, nil
// for nil: what the caller may not see is missing (404), a refused
// change is forbidden (403), an archived project is read-only, and
// anything else is logged and answers 500.
func (r *Resources) accessError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, module.ErrNoSuchProject):
		return resterrors.NewNotFound(loc.Get("project does not exist"))
	case errors.Is(err, module.ErrNoSuchTask):
		return resterrors.NewNotFound(loc.Get("task does not exist"))
	case errors.Is(err, module.ErrNoSuchBoard):
		return resterrors.NewNotFound(loc.Get("board does not exist"))
	case errors.Is(err, module.ErrNoSuchTaskStatus):
		return resterrors.NewNotFound(loc.Get("task status does not exist"))
	case errors.Is(err, module.ErrNotProjectMember):
		return resterrors.NewForbidden(
			loc.Get("you must be a project member or a workspace admin to perform this action"),
		)
	case errors.Is(err, module.ErrNotProjectAdmin):
		return resterrors.NewForbidden(
			loc.Get("you must be a project admin or a workspace admin to perform this action"),
		)
	case errors.Is(err, module.ErrProjectArchived):
		return resterrors.NewProjectArchived(loc.Get("unarchive the project to change it"))
	case errors.Is(err, module.ErrFavoritesLimitReached):
		return resterrors.New(resterrors.ProjectFavoritesLimitReached)
	case errors.Is(err, module.ErrNoSuchGroup):
		return resterrors.NewNotFound(loc.Get("project group does not exist"))
	case errors.Is(err, module.ErrMoveConflicts):
		var conflicts []resterrors.ErrorConflictData
		if c, ok := errors.AsType[*module.MoveConflictsError](err); ok {
			conflicts = slicesteroid.Map(c.Conflicts, func(c labels.Conflict) resterrors.ErrorConflictData {
				return resterrors.ErrorConflictData{Code: c.Code, Names: c.Names}
			})
		}
		return resterrors.New(resterrors.ProjectMoveConflicts).WithConflicts(conflicts)
	case errors.Is(err, module.ErrProjectNotInGroup):
		return resterrors.New(resterrors.ProjectNotInGroup)
	case errors.Is(err, module.ErrNotGroupAdmin):
		return resterrors.NewForbidden(
			loc.Get("you must be an admin of the project group or of the workspace to perform this action"),
		)
	default:
		r.logger.Warn("failed to check project access", zap.Error(err))
		return resterrors.NewServer()
	}
}

// projectOutputs returns the outputs of projects, with their groups as the
// caller sees them. A nil `user` sees no private group.
func (r *Resources) projectOutputs(
	ctx context.Context,
	ws wsPkg.Workspace,
	user *types.IDV7,
	list []module.Project,
) ([]ProjectOutput, error) {
	var ids []types.IDV7
	for _, p := range list {
		if g := p.Group(); g != nil && !slices.Contains(ids, *g) {
			ids = append(ids, *g)
		}
	}
	var caller types.IDV7
	if user != nil {
		caller = *user
	}
	groups, err := r.projects.GroupRefs(ctx, ids, actor(ws, caller))
	if err != nil {
		return nil, fmt.Errorf("failed to read the groups of projects: %w", err)
	}
	return slicesteroid.Map(list, func(p module.Project) ProjectOutput { return NewProjectOutput(p, groups) }), nil
}

// projectOutput is projectOutputs for one project, as a response.
func (r *Resources) projectOutput(
	ctx context.Context,
	ws wsPkg.Workspace,
	user *types.IDV7,
	p module.Project,
	status int,
) (route.Response, error) {
	out, err := r.projectOutputs(ctx, ws, user, []module.Project{p})
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: status, Response: out[0]}, nil
}

// projectDetailOutput is projectOutput with what only the routes reading
// one project give: whether the caller may take it out of its group, and
// switch the inheritance of its statuses.
func (r *Resources) projectDetailOutput(
	ctx context.Context,
	ws wsPkg.Workspace,
	user *types.IDV7,
	p module.Project,
) (route.Response, error) {
	resp, err := r.projectOutput(ctx, ws, user, p, http.StatusOK)
	if err != nil {
		return route.Response{}, err
	}
	out, _ := resp.Response.(ProjectOutput)
	canRemove := false
	if g := p.Group(); g != nil && user != nil {
		if canRemove, err = r.projects.CanManageGroup(ctx, *g, actor(ws, *user)); err != nil {
			return route.Response{}, fmt.Errorf("failed to check the group admin: %w", err)
		}
	}
	out.CanRemoveFromGroup = &canRemove
	canSwitch := false
	if user != nil {
		if canSwitch, err = r.projects.CanSwitchStatuses(ctx, p, actor(ws, *user)); err != nil {
			return route.Response{}, fmt.Errorf("failed to check who may switch statuses: %w", err)
		}
	}
	out.CanSwitchStatuses = &canSwitch
	resp.Response = out
	return resp, nil
}

// memberChangeError maps an error of a change of a project's members to
// its REST error: a right the project's group gives answers 409, naming
// the group.
func (r *Resources) memberChangeError(ctx context.Context, err error, what string) *resterrors.Error {
	loc := locale.Get(ctx)
	inherited, isInherited := errors.AsType[*module.InheritedError](err)
	switch {
	case isInherited && errors.Is(err, module.ErrProjectMemberInherited):
		return resterrors.New(resterrors.ProjectMemberInherited).
			WithGroup(inherited.Group.ID.String(), inherited.Group.Name)
	case isInherited && errors.Is(err, module.ErrProjectAdminInherited):
		return resterrors.New(resterrors.ProjectAdminInherited).
			WithGroup(inherited.Group.ID.String(), inherited.Group.Name)
	case errors.Is(err, module.ErrInvalidUser):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("user_id", loc.Get("one or more users are not members of this workspace"))
		return restErr
	default:
		r.logger.Warn("failed to "+what, zap.Error(err))
		return resterrors.NewServer()
	}
}

// actor returns the caller as an actor of the projects service; whether
// it administers the workspace is asked to `ws` (may be nil) only when a
// rule needs it.
func actor(ws wsPkg.Workspace, user types.IDV7) module.Actor {
	return module.Actor{User: user, Workspace: ws}
}

// groupFilter is the `group` filter of the project lists: a group, or
// the projects in no group (`none`); neither keeps every project.
type groupFilter struct {
	id   *types.IDV7
	none bool
}

// keeps reports whether a project passes the filter.
func (f groupFilter) keeps(p module.Project) bool {
	g := p.Group()
	switch {
	case f.none:
		return g == nil
	case f.id != nil:
		return g != nil && *g == *f.id
	default:
		return true
	}
}

// parseGroupFilter reads the `group` filter: empty, `none`, or a group's
// identifier (a 422 on `group` otherwise). It is checked here rather than
// by a validator, which the OpenAPI generator could not describe.
func parseGroupFilter(ctx context.Context, value string) (groupFilter, *resterrors.Error) {
	switch value {
	case "":
		return groupFilter{}, nil
	case groupNone:
		return groupFilter{none: true}, nil
	}
	id, err := types.NewIDV7(value)
	if err != nil {
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("group", locale.Get(ctx).Get("must be a project group identifier or none"))
		return groupFilter{}, restErr
	}
	return groupFilter{id: &id}, nil
}

// canManageBoard reports whether a user may edit or delete a board: its
// owner, or an admin once the board has no owner any more.
func canManageBoard(b module.Board, user types.IDV7, admin bool) bool {
	if b.Owner.Valid {
		return b.Owner.IDV7 == user
	}
	return admin
}
