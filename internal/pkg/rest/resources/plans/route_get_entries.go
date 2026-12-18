package plans

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/settings"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetFeatures lists the features a plan can include.
func (r *Resources) HandleGetFeatures(ctx context.Context, _ EntriesInput) (route.Response, error) {
	loc := locale.Get(ctx)
	features := plansPkg.Features()
	out := EntriesOutput{List: make([]EntryOutput, 0, len(features))}
	for _, f := range features {
		out.List = append(out.List, entryOutput(loc, string(f.Key), f.Title, f.Description))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleGetLimits lists the limits a plan can set on workspace settings.
func (r *Resources) HandleGetLimits(ctx context.Context, _ EntriesInput) (route.Response, error) {
	loc := locale.Get(ctx)
	limits := plansPkg.Limits()
	out := EntriesOutput{List: make([]EntryOutput, 0, len(limits))}
	for _, l := range limits {
		out.List = append(out.List, entryOutput(loc, string(l.Key), l.Title, l.Description))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetEntriesRoutes registers the GET /features and /limits routes.
func (r *Resources) RegisterGetEntriesRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/features",
		r.HandleGetFeatures,
		route.WithResponse(
			http.StatusOK,
			&EntriesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Features a plan can include"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists plan features")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the features a plan can include, each gating workspace settings; a workspace without a plan has them all",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/limits",
		r.HandleGetLimits,
		route.WithResponse(
			http.StatusOK,
			&EntriesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Limits a plan can set"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists plan limits")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the limits a plan can set on workspace settings; a workspace without a plan, or whose plan leaves a limit out, is not limited",
		)),
	)
}

func entryOutput(loc i18n.Locale, key, title, description string) EntryOutput {
	if description != "" {
		description = loc.GetC(settings.SETTING_DESCRIPTION_CONTEXT, description)
	}
	return EntryOutput{
		Key:         key,
		Title:       loc.GetC(settings.SETTING_TITLE_CONTEXT, title),
		Description: description,
	}
}
