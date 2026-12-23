package storages

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
)

//go:generate bptool inputs -in $GOFILE

// HandleDelete handles the DELETE request to remove a storage.
func (r *Resources) HandleDelete(ctx context.Context, in DeleteInput) (http.Header, error) {
	if err := r.storage.Delete(ctx, in.ID); err != nil {
		if errors.Is(err, storagePkg.ErrStorageInUse) {
			return nil, resterrors.NewConflict(
				locale.Get(ctx).Get("This storage is in use: workspaces or files are still on it."),
			)
		}
		return nil, fmt.Errorf("failed to delete storage: %w", err)
	}
	return nil, nil
}

// RegisterDeleteRoute registers the DELETE /{id} route on the REST server.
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
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage deleted"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspaces or files are still on the storage"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a storage")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Delete a storage by providing its identifier. A storage that workspaces, deleted ones not purged yet included, or files are still on cannot be deleted.",
			),
		),
	)
}
