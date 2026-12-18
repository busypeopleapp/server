package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID handles retrieving a project by its identifier.
func (r *Resources) HandleGetByID(ctx context.Context, in GetByIDInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}

	return r.projectDetailOutput(ctx, in.Workspace, authctx.GetUserID(ctx), p)
}

// RegisterGetByIDRoute registers the GET /{id} route on the REST server.
func (r *Resources) RegisterGetByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}",
		r.HandleGetByID,
		route.WithResponse(
			http.StatusOK,
			&ProjectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get project by id")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Get project information by providing its identifier"),
		),
		route.WithScope("tasks:read"),
	)
}
