package chats

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetNotifications reads the caller's chat notification preferences.
func (r *Resources) HandleGetNotifications(ctx context.Context, in GetNotificationsInput) (route.Response, error) {
	mode, err := r.chats.EmailMode(ctx, in.WorkspaceID, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read notification preferences")
	}
	return route.Response{StatusCode: http.StatusOK, Response: NotificationsOutput{Email: string(mode)}}, nil
}

// HandlePutNotifications changes the caller's chat notification
// preferences.
func (r *Resources) HandlePutNotifications(ctx context.Context, in PutNotificationsInput) (route.Response, error) {
	mode, err := r.chats.SetEmailMode(ctx, in.WorkspaceID, in.User.ID(), repository.ChatEmailMode(in.Email))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "change notification preferences")
	}
	return route.Response{StatusCode: http.StatusOK, Response: NotificationsOutput{Email: string(mode)}}, nil
}

// RegisterGetNotificationsRoute registers GET /notifications.
func (r *Resources) RegisterGetNotificationsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/notifications",
		gate(r, r.HandleGetNotifications),
		route.WithResponse(
			http.StatusOK,
			&NotificationsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Notification preferences"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read my chat notifications")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns how the caller is told by email about the chat messages they did not read in the workspace",
		)),
	)
}

// RegisterPutNotificationsRoute registers PUT /notifications.
func (r *Resources) RegisterPutNotificationsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPut,
		"/notifications",
		gate(r, r.HandlePutNotifications),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&NotificationsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Notification preferences"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change my chat notifications")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Chooses how the caller is told by email about the chat messages they did not read: mentions, direct and group messages, followed threads. batched sends them a little after they arrive, at most hourly and not while online; daily sends one digest a day; off sends none.",
		)),
	)
}
