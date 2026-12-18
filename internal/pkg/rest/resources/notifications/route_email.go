package notifications

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetEmailPrefs returns how the caller is told by email about their
// unread notifications in the session workspace; NoMailing while the
// instance sends no emails.
func (r *Resources) HandleGetEmailPrefs(ctx context.Context, in EmailPrefsInput) (route.Response, error) {
	if !r.mailing.Enabled(ctx) {
		return route.Response{}, resterrors.NewNoMailing()
	}
	prefs, err := r.notifications.GetEmailPrefs(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the notification email preferences: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getEmailPrefsOutput(prefs)}, nil
}

// HandlePutEmailPrefs changes how the caller is told by email about their
// unread notifications in the session workspace.
func (r *Resources) HandlePutEmailPrefs(ctx context.Context, in PutEmailPrefsInput) (route.Response, error) {
	if !r.mailing.Enabled(ctx) {
		return route.Response{}, resterrors.NewNoMailing()
	}
	prefs, err := r.notifications.SetEmailPrefs(ctx, in.WorkspaceID, in.Session.User, module.EmailPrefs{
		Mode:          repository.NotificationEmailMode(in.Mode),
		DailyTime:     in.DailyTime,
		BatchedPerDay: in.BatchedPerDay,
	})
	if errors.Is(err, module.ErrInvalidEmailPrefs) {
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("daily_time", locale.Get(ctx).Get("a time of day, as HH:MM"))
		return route.Response{}, restErr
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to set the notification email preferences: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getEmailPrefsOutput(prefs)}, nil
}

// RegisterEmailRoutes registers the email preferences routes.
func (r *Resources) RegisterEmailRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/email", r.HandleGetEmailPrefs,
		route.WithResponse(http.StatusOK, &EmailPrefsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The caller's notification email preferences")),
		route.WithResponse(http.StatusNotImplemented, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The instance sends no emails")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get notification email preferences")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/email", r.HandlePutEmailPrefs,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &EmailPrefsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The caller's new notification email preferences")),
		route.WithResponse(http.StatusNotImplemented, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The instance sends no emails")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set notification email preferences")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"How the caller is told by email about their unread notifications in the session workspace: daily (the default) at daily_time in their time zone, else the workspace's; batched, at most batched_per_day emails a day, spaced out, none while they are online; or off.",
		)),
	)
}
