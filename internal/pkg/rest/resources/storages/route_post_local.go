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

// HandlePostLocal handles the POST request to create a new local-filesystem storage.
func (r *Resources) HandlePostLocal(ctx context.Context, in PostLocalInput) (route.Response, error) {
	s, err := r.storage.CreateLocal(ctx, in.Name, in.Settings)
	if err != nil {
		if errors.Is(err, storagePkg.ErrNameAlreadyUsed) {
			return route.Response{}, resterrors.NewConflict(
				locale.Get(ctx).Get("a storage with this name already exists"),
			)
		}
		if errors.Is(err, storagePkg.ErrNameInvalid) {
			return route.Response{}, resterrors.NewInvalidRequest(
				locale.Get(ctx).Get("storage name is invalid"),
			)
		}
		return route.Response{}, fmt.Errorf("failed to create local storage: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   getStorageOutput(s),
	}, nil
}

// RegisterPostLocalRoute registers the POST /local route for creating a local storage.
func (r *Resources) RegisterPostLocalRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/local",
		r.HandlePostLocal,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&StorageOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created storage information"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A storage with this name already exists"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage name is invalid"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a local storage")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Create a new local-filesystem storage"),
		),
	)
}
