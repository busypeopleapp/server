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

// HandlePutDefault handles the PUT request promoting a storage to the instance default.
func (r *Resources) HandlePutDefault(ctx context.Context, in PutDefaultInput) (http.Header, error) {
	if err := r.storage.SetDefault(ctx, in.ID); err != nil {
		if errors.Is(err, storagePkg.ErrNoSuchStorage) {
			return nil, resterrors.NewNotFound(
				locale.Get(ctx).Get("storage does not exist"),
			)
		}
		return nil, fmt.Errorf("failed to set default storage: %w", err)
	}
	return nil, nil
}

// RegisterPutDefaultRoute registers the PUT /{id}/default route on the REST server.
func (r *Resources) RegisterPutDefaultRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPut,
		"/{id}/default",
		r.HandlePutDefault,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage promoted to default"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set a storage as default")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Promote the given storage to the instance default. The previous default, if any, is atomically demoted.",
			),
		),
	)
}
