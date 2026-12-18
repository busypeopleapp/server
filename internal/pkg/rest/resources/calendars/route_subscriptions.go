package calendars

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetSharedCalendars lists the workspace's shared calendars, with
// whether the caller subscribed to them.
func (r *Resources) HandleGetSharedCalendars(ctx context.Context, in SharedCalendarsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, total, err := r.calendars.SharedCalendars(ctx, in.WorkspaceID, in.Search, in.Offset(), in.Limit(), a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list shared calendars")
	}
	out := CalendarsOutput{List: make([]CalendarOutput, 0, len(list))}
	for _, c := range list {
		out.List = append(out.List, getCalendarOutput(c))
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandlePutSubscription subscribes the caller to a calendar.
func (r *Resources) HandlePutSubscription(ctx context.Context, in CalendarInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.Subscribe(ctx, in.WorkspaceID, in.ID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "subscribe to a calendar")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getCalendarOutput(c)}, nil
}

// HandleDeleteSubscription unsubscribes the caller from a calendar.
func (r *Resources) HandleDeleteSubscription(ctx context.Context, in CalendarInput) (http.Header, error) {
	return r.HandleDeletePrefs(ctx, in)
}

// RegisterGetSharedCalendarsRoute registers GET /shared.
func (r *Resources) RegisterGetSharedCalendarsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/shared", r.HandleGetSharedCalendars,
		route.WithPagination(),
		route.WithPaginatedResponse(&CalendarsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Shared calendars, by name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List shared calendars")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists every shared calendar of the workspace, by name, to subscribe to: with subscribed, access (full, or busy for a private one the caller does not manage, whose name and description are hidden), color, description and can_manage. search matches the names the caller may read.",
		)),
	)
}

// RegisterPutSubscriptionRoute registers PUT /{id}/subscription.
func (r *Resources) RegisterPutSubscriptionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/subscription", r.HandlePutSubscription,
		route.WithResponse(http.StatusOK, &CalendarOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The calendar")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Subscribe to a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds a shared calendar, or another member's, to the caller's list (GET /calendars) and their CalDAV accounts, keeping their prefs when it is there already. Nothing else depends on subscriptions: events, stats, invitations and .ics feeds read calendars by access.",
		)),
	)
}

// RegisterDeleteSubscriptionRoute registers DELETE /{id}/subscription.
func (r *Resources) RegisterDeleteSubscriptionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/subscription", r.HandleDeleteSubscription,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Unsubscribed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unsubscribe from a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Takes a calendar out of the caller's list and CalDAV accounts, with their prefs. Shared calendars the caller manages stay listed; an .ics feed of it keeps working.",
		)),
	)
}
