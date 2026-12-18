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

// HandlePostS3 handles the POST request to create a new S3 storage.
func (r *Resources) HandlePostS3(ctx context.Context, in PostS3Input) (route.Response, error) {
	s, err := r.storage.CreateS3(ctx, in.Name, in.Settings)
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
		return route.Response{}, fmt.Errorf("failed to create s3 storage: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   getStorageOutput(s),
	}, nil
}

// RegisterPostS3Route registers the POST /s3 route for creating an S3 storage.
func (r *Resources) RegisterPostS3Route(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/s3",
		r.HandlePostS3,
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
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create an S3 storage")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Create a new S3 (or S3-compatible) storage"),
		),
	)
}
