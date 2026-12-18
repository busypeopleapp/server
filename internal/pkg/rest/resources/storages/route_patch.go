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

// HandlePatch handles the PATCH request to update a storage.
func (r *Resources) HandlePatch(ctx context.Context, in PatchInput) (route.Response, error) {
	var settings []byte
	if in.Settings != nil {
		settings = UnwrapSettingsBlob(in.Settings)
	}
	s, err := r.storage.Update(ctx, in.ID, storagePkg.UpdateParams{
		Name:     in.Name,
		Settings: settings,
	})
	if err != nil {
		if errors.Is(err, storagePkg.ErrNoSuchStorage) {
			return route.Response{}, resterrors.NewNotFound(
				locale.Get(ctx).Get("storage does not exist"),
			)
		}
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
		return route.Response{}, fmt.Errorf("failed to update storage: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getStorageOutput(s),
	}, nil
}

// RegisterPatchRoute registers the PATCH /{id} route on the REST server.
func (r *Resources) RegisterPatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{id}",
		r.HandlePatch,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&StorageOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated storage information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Storage does not exist"),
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
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a storage")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Update storage properties by providing its identifier"),
		),
	)
}
