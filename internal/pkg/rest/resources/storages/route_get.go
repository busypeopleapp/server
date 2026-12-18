package storages

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet handles the GET request to list and search storages.
func (r *Resources) HandleGet(ctx context.Context, in ListInput) (route.Response, error) {
	params := storagePkg.ListParams{
		Limit:     in.Limit(),
		Offset:    in.Offset(),
		Order:     storagePkg.ListParamsOrder(in.Order),
		OrderDesc: in.OrderDesc,
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	if in.Type != "" {
		t := repository.StorageType(in.Type)
		params.Type = &t
	}

	res, total, err := r.storage.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list storages: %w", err)
	}

	list := slicesteroid.Map(res, getStorageOutput)
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		StoragesOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET route to list and search storages.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(&StoragesOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Storages list")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets storages")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Gets a list of storages with optional name and type filters"),
		),
	)
}
