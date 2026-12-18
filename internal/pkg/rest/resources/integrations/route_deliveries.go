package integrations

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetDeliveries lists an integration's webhook deliveries, newest
// first.
func (r *Resources) HandleGetDeliveries(ctx context.Context, in DeliveriesInput) (route.Response, error) {
	list, total, err := r.integrations.Deliveries(ctx, in.WorkspaceID, in.ID, in.Limit(), in.Offset())
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	out := slicesteroid.Map(list, getDeliveryOutput)
	resp, restErr := route.MakePaginatedResponse(
		ctx, DeliveriesListOutput{List: out}, int64(len(out)), in.Offset(), total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandlePostResumeWebhooks resumes an integration's paused webhook.
func (r *Resources) HandlePostResumeWebhooks(ctx context.Context, in IDInput) (route.Response, error) {
	i, err := r.integrations.ResumeWebhooks(ctx, in.WorkspaceID, in.ID, in.Session.User)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return r.integrationResponse(ctx, i)
}

// registerDeliveryRoutes registers the routes of an integration's
// webhook deliveries.
func (r *Resources) registerDeliveryRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	notFound := route.WithResponse(http.StatusNotFound, &resterrors.Error{},
		loc.GetD(route.SPECS_DOC_DOMAIN, "No such integration in the workspace"))
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/deliveries", r.HandleGetDeliveries,
		route.WithPagination(),
		route.WithPaginatedResponse(&DeliveriesListOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Webhook deliveries, newest first")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List an integration's webhook deliveries")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The delivery log of an integration's webhook, newest event first, kept 7 days: each event's type, state (pending, delivered or dropped, and why), attempts, last answer or error.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/webhooks/resume", r.HandlePostResumeWebhooks,
		route.WithResponse(http.StatusOK, &IntegrationOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Resumed")),
		notFound,
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Its webhook is not paused")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Resume an integration's webhook")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Resumes the webhook of an integration paused after failing for a day: its events waiting are sent again right away.",
		)),
	)
}
