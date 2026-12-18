package plans

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet handles the GET request to list and search plans.
func (r *Resources) HandleGet(ctx context.Context, in ListInput) (route.Response, error) {
	params := plansPkg.ListParams{
		Limit:     in.Limit(),
		Offset:    in.Offset(),
		Order:     plansPkg.ListParamsOrder(in.Order),
		OrderDesc: in.OrderDesc,
	}
	if in.Name != "" {
		params.Name = &in.Name
	}

	res, total, err := r.plans.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list plans: %w", err)
	}

	list := slicesteroid.Map(res, getPlanOutput)
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		PlansOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET route to list and search plans.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(&PlansOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Plans list")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets plans")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Gets a list of plans with an optional name filter"),
		),
	)
}
