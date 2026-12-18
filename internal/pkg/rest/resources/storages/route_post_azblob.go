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

// HandlePostAzureBlob handles the POST request to create a new Azure Blob storage.
func (r *Resources) HandlePostAzureBlob(ctx context.Context, in PostAzureBlobInput) (route.Response, error) {
	s, err := r.storage.CreateAzureBlob(ctx, in.Name, in.Settings)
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
		return route.Response{}, fmt.Errorf("failed to create azblob storage: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   getStorageOutput(s),
	}, nil
}

// RegisterPostAzureBlobRoute registers the POST /azblob route for creating an Azure Blob storage.
func (r *Resources) RegisterPostAzureBlobRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/azblob",
		r.HandlePostAzureBlob,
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
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create an Azure Blob storage")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Create a new Azure Blob Storage storage on a container. It authenticates with Entra ID (workload identity), or with the account key for Azurite. The settings are checked with a write and a delete in the container",
			),
		),
	)
}
