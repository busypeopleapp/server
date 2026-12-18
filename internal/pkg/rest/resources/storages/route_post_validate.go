package storages

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostValidate handles the POST request validating driver settings
// without persisting anything. Returns 204 on success and 422 with the
// driver's own error message when the settings are rejected.
func (r *Resources) HandlePostValidate(ctx context.Context, in PostValidateInput) (http.Header, error) {
	if err := r.storage.ValidateSettings(
		ctx,
		repository.StorageType(in.Type),
		UnwrapSettingsBlob(in.Settings),
	); err != nil {
		return nil, resterrors.NewInvalidRequest(err.Error())
	}
	return nil, nil
}

// RegisterPostValidateRoute registers the POST /validate route on the REST server.
func (r *Resources) RegisterPostValidateRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/validate",
		r.HandlePostValidate,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Settings are valid"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Settings are not valid"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Validate driver settings")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Validate driver settings without persisting anything. Runs the same JSON parsing and live startup probe (e.g. an S3 PUT/DELETE round-trip) that Create and Update do, so credential and connectivity issues surface here too.",
			),
		),
	)
}
