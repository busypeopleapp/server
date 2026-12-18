package files

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID handles the GET request to retrieve a file by identifier.
func (r *Resources) HandleGetByID(ctx context.Context, in GetInput) (route.Response, error) {
	f, err := r.getFile(ctx, in.AuthenticatedWorkspaceUser, in.ID, accessRead)
	if err != nil {
		return route.Response{}, err
	}

	variants, err := r.files.GetVariants(ctx, f.ID())
	if err != nil {
		return route.Response{}, mapFileError(ctx, err, "failed to list file variants")
	}

	return route.Response{Response: getFileOutput(f, variants)}, nil
}

// RegisterGetByIDRoute registers the GET /{id} route.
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
			&FileOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "File information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such file"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a file")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Gets a file's metadata and renditions by providing its identifier"),
		),
		route.WithAnyIntegration(),
	)
}
