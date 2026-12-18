package calendars

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-http-utils/headers"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetFeed reads the caller's feed of a calendar.
func (r *Resources) HandleGetFeed(ctx context.Context, in CalendarInput) (route.Response, error) {
	return r.getFeed(ctx, in.AuthenticatedWorkspaceUser, module.FeedTarget{Calendar: &in.ID})
}

// HandlePostFeed makes the caller's feed of a calendar, or replaces its
// URL.
func (r *Resources) HandlePostFeed(ctx context.Context, in CalendarInput) (route.Response, error) {
	return r.postFeed(ctx, in.AuthenticatedWorkspaceUser, module.FeedTarget{Calendar: &in.ID})
}

// HandleDeleteFeed revokes the caller's feed of a calendar.
func (r *Resources) HandleDeleteFeed(ctx context.Context, in CalendarInput) (http.Header, error) {
	return nil, r.deleteFeed(ctx, in.AuthenticatedWorkspaceUser, module.FeedTarget{Calendar: &in.ID})
}

// HandleGetProjectFeed reads the caller's feed of a project calendar.
func (r *Resources) HandleGetProjectFeed(ctx context.Context, in ProjectFeedInput) (route.Response, error) {
	return r.getFeed(ctx, in.AuthenticatedWorkspaceUser, module.FeedTarget{Project: &in.Project})
}

// HandlePostProjectFeed makes the caller's feed of a project calendar, or
// replaces its URL.
func (r *Resources) HandlePostProjectFeed(ctx context.Context, in ProjectFeedInput) (route.Response, error) {
	return r.postFeed(ctx, in.AuthenticatedWorkspaceUser, module.FeedTarget{Project: &in.Project})
}

// HandleDeleteProjectFeed revokes the caller's feed of a project calendar.
func (r *Resources) HandleDeleteProjectFeed(ctx context.Context, in ProjectFeedInput) (http.Header, error) {
	return nil, r.deleteFeed(ctx, in.AuthenticatedWorkspaceUser, module.FeedTarget{Project: &in.Project})
}

// HandleGetFeedContent serves a feed to calendar apps, as iCalendar.
func (r *Resources) HandleGetFeedContent(ctx context.Context, in GetFeedContentInput) (route.Response, error) {
	content, err := r.calendars.FeedContent(ctx, strings.TrimSuffix(in.Token, ".ics"))
	if errors.Is(err, module.ErrNoSuchFeed) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("feed does not exist"))
	}
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read a feed")
	}
	h := http.Header{}
	h.Set(headers.CacheControl, "private, max-age=300")
	h.Set(headers.ContentDisposition, `inline; filename="calendar.ics"`)
	return route.Response{
		StatusCode:    http.StatusOK,
		Body:          io.NopCloser(bytes.NewReader(content)),
		ContentType:   "text/calendar; charset=utf-8",
		ContentLength: int64(len(content)),
		Headers:       h,
	}, nil
}

// RegisterGetFeedContentRoute registers GET /feeds/{token}.
func (r *Resources) RegisterGetFeedContentRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/feeds/{token}",
		r.HandleGetFeedContent,
		route.WithResponse(
			http.StatusOK,
			&route.BinaryResponse{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The calendar, as iCalendar (text/calendar)"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such feed, or it cannot be read anymore"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Fetch a calendar feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Serves a calendar to calendar apps, read-only, from a year ago to five years ahead, read as the member who made the feed reads it now. The secret token is the only credential. 404 once the feed is revoked, the member lost access, the workspace turned calendars off, its plan no longer includes external calendar sync, or its admins turned it off (workspace setting calendars.sync; the feed works again once sync is back).",
		)),
	)
}

// RegisterGetFeedRoute registers GET /{id}/feed.
func (r *Resources) RegisterGetFeedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/feed", r.HandleGetFeed,
		route.WithResponse(http.StatusOK, &FeedOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The feed, without its URL")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a calendar's feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads the caller's .ics feed of a calendar (404 when they have none). Its URL is given only when it is made.",
		)),
	)
}

// RegisterPostFeedRoute registers POST /{id}/feed.
func (r *Resources) RegisterPostFeedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/feed",
		r.HandlePostFeed,
		route.WithResponse(
			http.StatusCreated,
			&FeedOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The feed, with its URL"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewPlanLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The workspace's plan does not include external calendar sync (PlanLimit), or its admins turned it off (Forbidden, workspace setting calendars.sync)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Make a calendar's feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes the caller's secret .ics URL of a calendar, for calendar apps; making it again replaces the URL. Only the owner exports a personal calendar; a shared one, anyone who reads its events (403 for busy slots only).",
		)),
	)
}

// RegisterDeleteFeedRoute registers DELETE /{id}/feed.
func (r *Resources) RegisterDeleteFeedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/feed", r.HandleDeleteFeed,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Feed revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a calendar's feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes the caller's .ics feed of a calendar: its URL stops working",
		)),
	)
}

// RegisterGetProjectFeedRoute registers GET /projects/{project}/feed.
func (r *Resources) RegisterGetProjectFeedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/projects/{project}/feed", r.HandleGetProjectFeed,
		route.WithResponse(http.StatusOK, &FeedOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The feed, without its URL")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a project calendar's feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads the caller's .ics feed of a project calendar (404 when they have none). Its URL is given only when it is made.",
		)),
	)
}

// RegisterPostProjectFeedRoute registers POST /projects/{project}/feed.
func (r *Resources) RegisterPostProjectFeedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/projects/{project}/feed",
		r.HandlePostProjectFeed,
		route.WithResponse(
			http.StatusCreated,
			&FeedOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The feed, with its URL"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewPlanLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The workspace's plan does not include external calendar sync (PlanLimit), or its admins turned it off (Forbidden, workspace setting calendars.sync)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Make a project calendar's feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes the caller's secret .ics URL of a project calendar, for calendar apps, if they read the project; making it again replaces the URL",
		)),
	)
}

// RegisterDeleteProjectFeedRoute registers DELETE /projects/{project}/feed.
func (r *Resources) RegisterDeleteProjectFeedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/projects/{project}/feed", r.HandleDeleteProjectFeed,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Feed revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a project calendar's feed")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes the caller's .ics feed of a project calendar: its URL stops working",
		)),
	)
}

// getFeed reads the caller's feed of a calendar.
func (r *Resources) getFeed(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	target module.FeedTarget,
) (route.Response, error) {
	a, err := actor(ctx, in)
	if err != nil {
		return route.Response{}, err
	}
	f, err := r.calendars.Feed(ctx, in.WorkspaceID, target, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read a feed")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getFeedOutput(f, "")}, nil
}

// postFeed makes the caller's feed of a calendar, and gives its URL.
func (r *Resources) postFeed(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	target module.FeedTarget,
) (route.Response, error) {
	a, err := actor(ctx, in)
	if err != nil {
		return route.Response{}, err
	}
	f, token, err := r.calendars.CreateFeed(ctx, in.WorkspaceID, target, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "make a feed")
	}
	url := strings.TrimSuffix(r.publicURL, "/") + "/" + ResourceID + "/feeds/" + token + ".ics"
	return route.Response{StatusCode: http.StatusCreated, Response: getFeedOutput(f, url)}, nil
}

// deleteFeed revokes the caller's feed of a calendar.
func (r *Resources) deleteFeed(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	target module.FeedTarget,
) error {
	a, err := actor(ctx, in)
	if err != nil {
		return err
	}
	if err = r.calendars.DeleteFeed(ctx, in.WorkspaceID, target, a); err != nil {
		return handleErr(ctx, err, "revoke a feed")
	}
	return nil
}
