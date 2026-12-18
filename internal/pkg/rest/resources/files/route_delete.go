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

// HandleDelete handles the DELETE request to remove a file.
func (r *Resources) HandleDelete(ctx context.Context, in DeleteInput) (http.Header, error) {
	if _, err := r.getFile(ctx, in.AuthenticatedWorkspaceUser, in.ID, accessWrite); err != nil {
		return nil, err
	}

	if err := r.files.Delete(ctx, in.ID); err != nil {
		return nil, mapFileError(ctx, err, "failed to delete file")
	}
	return nil, nil
}

// RegisterDeleteRoute registers the DELETE /{id} route.
func (r *Resources) RegisterDeleteRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{id}",
		r.HandleDelete,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "File deleted"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such file"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a file")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Deletes a file, its renditions and their content"),
		),
		route.WithScope("files:write"),
	)
}
