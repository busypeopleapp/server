package projects

import (
	"context"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteID handles deleting a project. Only workspace admins may delete.
func (r *Resources) HandleDeleteID(ctx context.Context, in DeleteIDInput) (http.Header, error) {
	if _, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID); restErr != nil {
		return nil, restErr
	}

	if err := r.projects.Delete(ctx, in.ID, authctx.GetUserID(ctx)); err != nil {
		if errors.Is(err, module.ErrNoSuchProject) {
			return nil, resterrors.NewNotFound()
		}
		r.logger.Warn("failed to delete project", zap.Error(err))
		return nil, resterrors.NewServer()
	}
	return nil, nil
}

// RegisterDeleteIDRoute registers the DELETE /{id} route.
func (r *Resources) RegisterDeleteIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{id}",
		r.HandleDeleteID,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project deleted"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete project")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a project by providing its identifier"),
		),
	)
}
