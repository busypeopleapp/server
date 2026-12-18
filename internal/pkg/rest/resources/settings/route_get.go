package settings

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// RegisterGetRoute registers the GET / route for listing settings.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(&SettingsOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Settings list")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets settings")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets a list of settings with an optional filter",
			),
		),
	)
}

// HandleGet handles the GET / route for listing settings.
func (r *Resources) HandleGet(ctx context.Context, in InputGet) (route.Response, error) {
	loc := locale.Get(ctx)
	categories := slicesteroid.Map(in.Categories, func(str string) settings.Key {
		return settings.Key(str)
	})
	settings, total, countByCategory, err := r.settings.Search(
		ctx,
		loc,
		categories,
		in.Search,
		in.OnlyModified,
		in.Offset(),
		in.Limit(),
	)
	if err != nil {
		return route.Response{}, err
	}

	res := make([]SettingOutput, 0)
	for _, catSettings := range settings {
		for _, setting := range catSettings {
			res = append(res, SettingToOutput(*setting, false, loc))
		}
	}

	counts := make([]CategoryCountOutput, 0, len(countByCategory))
	for catKey, count := range countByCategory {
		counts = append(counts, CategoryCountOutput{Key: string(catKey), Count: numbers.Unsigned[uint64](count)})
	}

	resp, restErr := route.MakePaginatedResponse(
		ctx,
		SettingsOutput{List: res, CountByCategory: counts},
		int64(len(res)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}
