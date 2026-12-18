package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteTaskStatus drops a task status. The domain layer
// refuses the delete when the status is still in use — by tasks
// (`ErrTaskStatusInUse`) or by other statuses' `after_statuses`
// (`ErrTaskStatusReferenced`); both surface as 409 with the
// offending count in the message so the UI can prompt the user
// to migrate first.
//
// Project / workspace admin gate. Registered via [rest.AddNoOutputRoute]
// — the success response is `204 No Content` with no body.
func (r *Resources) HandleDeleteTaskStatus(ctx context.Context, in DeleteTaskStatusInput) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}
	if restErr = r.requireStatusInProject(ctx, in.StatusID, in.ID); restErr != nil {
		return nil, restErr
	}

	if err := r.projects.DeleteTaskStatus(ctx, in.StatusID); err != nil {
		return nil, statusError(ctx, err, "failed to delete task status")
	}
	return nil, nil
}

// RegisterDeleteTaskStatusRoute registers DELETE /{id}/task-statuses/{status_id}.
func (r *Resources) RegisterDeleteTaskStatusRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/task-statuses/{status_id}", r.HandleDeleteTaskStatus,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a task status")),
	)
}
