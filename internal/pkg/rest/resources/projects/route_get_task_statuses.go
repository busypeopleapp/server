package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTaskStatuses lists statuses of a project in creation order
// (statuses have no manual position; clients order columns themselves,
// e.g. along the workflow graph). Available to any active workspace
// member of the project's workspace — same visibility as members /
// activities.
func (r *Resources) HandleGetTaskStatuses(ctx context.Context, in GetTaskStatusesInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}

	statuses, err := r.projects.ListTaskStatuses(ctx, in.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list task statuses: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   statusesrest.TaskStatuses(statuses),
	}, nil
}

// RegisterGetTaskStatusesRoute registers GET /{id}/task-statuses.
func (r *Resources) RegisterGetTaskStatusesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/task-statuses", r.HandleGetTaskStatuses,
		route.WithResponse(http.StatusOK, &statusesrest.TaskStatusesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task statuses of the project")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List task statuses of a project")),
		route.WithScope("tasks:read"),
	)
}
