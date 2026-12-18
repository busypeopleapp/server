package settings

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/settings"
)

//go:generate bptool inputs -in $GOFILE

// RegisterGetCategoriesRoute registers the GET /categories route for listing setting categories.
func (r *Resources) RegisterGetCategoriesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/categories",
		r.HandleGetCategories,
		route.WithResponse(
			http.StatusOK,
			&CategoriesOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Categories list"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets setting categories")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets the list of all setting categories",
			),
		),
	)
}

// HandleGetCategories handles the GET /categories route for listing setting categories.
func (r *Resources) HandleGetCategories(ctx context.Context, _ InputGetCategories) (route.Response, error) {
	loc := locale.Get(ctx)
	categories := module.ListCategories()

	res := make([]CategoryOutput, 0, len(categories))
	for _, cat := range categories {
		res = append(res, CategoryToOutput(cat, loc))
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   CategoriesOutput{List: res},
	}, nil
}
