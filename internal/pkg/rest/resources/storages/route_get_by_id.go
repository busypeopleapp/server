package storages

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID handles retrieving a storage by its identifier.
func (r *Resources) HandleGetByID(ctx context.Context, in GetInput) (route.Response, error) {
	s, err := r.storage.Get(ctx, in.ID)
	if errors.Is(err, storagePkg.ErrNoSuchStorage) {
		return route.Response{}, resterrors.NewNotFound(
			locale.Get(ctx).Get("storage does not exist"),
		)
	}
	if err != nil {
		return route.Response{}, err
	}

	out := getStorageOutput(s)
	if in.Sensitive {
		out = getStorageOutputWithSecrets(s)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   out,
	}, nil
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
			&StorageOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get storage by id")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Get storage information by providing its identifier. Its settings have their secrets redacted, unless sensitive is true",
			),
		),
	)
}
