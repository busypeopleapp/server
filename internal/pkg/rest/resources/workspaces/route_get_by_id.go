package workspaces

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// HandleGetByID handles retrieving a workspace by its identifier.
func (r *Resources) HandleGetByID(ctx context.Context, in GetByIDInput) (route.Response, error) {
	ws, err := r.ws.Get(ctx, in.ID)
	return r.getWSResponse(ctx, ws, err)
}

//go:generate bptool inputs -in $GOFILE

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
			&WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace does not exist or is disabled"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get workspace by id")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Get workspace information by providing its identifier"),
		),
	)
}

func (r *Resources) getWSResponse(ctx context.Context, ws workspaces.Workspace, err error) (route.Response, error) {
	loc := locale.Get(ctx)

	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return route.Response{}, resterrors.NewNotFound(
			loc.Get("Workspace does not exist or is disabled"),
		)
	}
	if err != nil {
		return route.Response{}, err
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   r.getWorkspaceOutput(ctx, ws),
	}, nil
}
