package settings

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/settings"
)

//go:generate bptool inputs -in $GOFILE

// RegisterGetKeyRoute registers the GET route for retrieving a single setting by key.
func (r *Resources) RegisterGetKeyRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{key}",
		r.HandleGetKey,
		route.WithResponse(http.StatusOK, &SettingOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Setting")),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Setting not found"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets a setting")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets setting specifications and value by its key",
			),
		),
	)
}

// HandleGetKey handles the GET request for a single setting identified by key.
func (r *Resources) HandleGetKey(ctx context.Context, in InputGetKey) (route.Response, error) {
	loc := locale.Get(ctx)
	cat, k, err := module.SplitKey(module.Key(in.Name))
	if err != nil {
		return route.Response{}, resterrors.NewBadRequest(
			loc.Get("key is not valid"),
		)
	}

	v := r.settings.Inspect(ctx, cat, k, in.Sensitive)
	if v == nil {
		return route.Response{}, resterrors.NewNotFound(
			loc.Get("no such setting"),
		)
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   SettingToOutput(*v, in.Sensitive, loc),
	}, nil
}
