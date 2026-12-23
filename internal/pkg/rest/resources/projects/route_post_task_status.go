package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostTaskStatus creates a new task status. Project / workspace
// admin only — same gate as project member / admin management.
func (r *Resources) HandlePostTaskStatus(ctx context.Context, in PostTaskStatusInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}

	s, err := r.projects.CreateTaskStatus(ctx, module.CreateTaskStatusParams{
		Project:       in.ID,
		Name:          in.Name,
		Color:         in.Color,
		FromTodo:      in.FromTodo,
		AfterStatuses: in.AfterStatuses,
		VisualEditorX: in.VisualEditorX,
		VisualEditorY: in.VisualEditorY,
		Completes:     in.Completes,
	})
	if err != nil {
		return route.Response{}, statusError(ctx, err, "failed to create task status")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: statusesrest.TaskStatus(s)}, nil
}

// RegisterPostTaskStatusRoute registers POST /{id}/task-statuses.
func (r *Resources) RegisterPostTaskStatusRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/task-statuses", r.HandlePostTaskStatus,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &statusesrest.TaskStatusOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The newly-created task status")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A status with the same name already exists in the project")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "TaskStatusManagedByGroup: the project uses its group's statuses")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a task status")),
	)
}
