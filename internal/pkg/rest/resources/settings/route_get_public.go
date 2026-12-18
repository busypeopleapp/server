package settings

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// RegisterGetPublicRoute registers the GET /public route for listing public settings.
func (r *Resources) RegisterGetPublicRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/public",
		r.HandleGetPublic,
		route.WithResponse(
			http.StatusOK,
			&PublicSettingsOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Settings list"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets public settings")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets the list of public settings, whether live updates run on the instance (realtime_enabled), whether it sends emails (mailing_enabled), and whether documents can be exported as PDF (pdf_enabled)",
			),
		),
	)
}

// HandleGetPublic handles the GET /public route for listing public settings.
func (r *Resources) HandleGetPublic(ctx context.Context, _ InputGetPublic) (route.Response, error) {
	settings, err := r.settings.Public(ctx)
	if err != nil {
		return route.Response{}, err
	}

	res := make([]PublicSettingOutput, 0)
	for _, catSettings := range settings {
		for _, setting := range catSettings {
			res = append(res, SettingToPublicOutput(*setting))
		}
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response: PublicSettingsOutput{
			List:            res,
			RealtimeEnabled: r.realtime.Enabled(),
			MailingEnabled:  r.mailing.Enabled(ctx),
			PDFEnabled:      r.pdf.Enabled(ctx),
		},
	}, nil
}
