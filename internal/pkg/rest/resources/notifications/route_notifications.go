package notifications

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleList lists the caller's notifications in the session workspace,
// newest first.
func (r *Resources) HandleList(ctx context.Context, in ListInput) (route.Response, error) {
	list, total, err := r.notifications.List(ctx, module.ListParams{
		Workspace: in.WorkspaceID, User: in.Session.User, UnreadOnly: in.Unread,
		Limit: in.Limit(), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list notifications: %w", err)
	}
	out := slicesteroid.Map(list, getNotificationOutput)
	resp, restErr := route.MakePaginatedResponse(ctx, ListOutput{List: out}, int64(len(out)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandleUnreadCount counts the caller's unread notifications.
func (r *Resources) HandleUnreadCount(ctx context.Context, in UnreadCountInput) (route.Response, error) {
	n, err := r.notifications.UnreadCount(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to count unread notifications: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: UnreadCountOutput{Unread: n}}, nil
}

// HandleRead marks the caller's notifications read: some, or all.
func (r *Resources) HandleRead(ctx context.Context, in ReadInput) (route.Response, error) {
	n, err := r.notifications.MarkRead(ctx, in.WorkspaceID, in.Session.User, in.IDs)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to mark notifications read: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: ReadOutput{Read: n}}, nil
}

// RegisterRoutes registers the notifications routes.
func (r *Resources) RegisterRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/unread_count", r.HandleUnreadCount,
		route.WithResponse(http.StatusOK, &UnreadCountOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"How many notifications are unread")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Count unread notifications")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/read", r.HandleRead,
		route.WithAllowedInReadOnly(),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ReadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"How many notifications were marked read")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Mark notifications read")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Mark the caller's notifications of the session workspace read: those given, or all of them when none are.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "", r.HandleList,
		route.WithPagination(),
		route.WithPaginatedResponse(&ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Notifications, newest first")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List notifications")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"List the caller's notifications in the session workspace, newest first, or only the unread ones. A notification tells what happened (kind) and what it concerns, as identifiers to resolve through the API.",
		)),
	)
}
