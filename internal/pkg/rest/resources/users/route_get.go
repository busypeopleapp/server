package users

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet handles the GET request to list and search users.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	params := usersPkg.ListParams{
		Limit:     in.Limit(),
		Offset:    in.Offset(),
		Workspace: in.Workspace,
		Order:     usersPkg.ListParamsOrder(in.Order),
		OrderDesc: in.OrderDesc,
		Bots:      in.Bots,
	}
	if in.Email != "" {
		params.Email = &in.Email
	}

	res, total, err := r.users.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search users: %w", err)
	}

	list := slicesteroid.Map(res, getUserOutput)
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		UsersOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET request to list and search users.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(&UsersOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Users list")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets users")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets a list of users with an optional filter",
			),
		),
	)
}
