package home

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/numbers"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetSummary counts what needs the caller today, its counts read in
// parallel, one query each.
func (r *Resources) HandleGetSummary(ctx context.Context, in SummaryInput) (route.Response, error) {
	user, ws := in.User.ID(), in.WorkspaceID
	admin, err := in.Workspace.IsAdmin(ctx, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	loc, err := r.workHours.Location(ctx, ws, in.User.TimeZone())
	if err != nil {
		return route.Response{}, err
	}
	now := time.Now()
	today, tomorrow := workhours.Day(now, loc)

	var out SummaryOutput
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		n, errCount := r.calendars.PendingInvitations(gctx, ws, user, now)
		out.Invitations = numbers.Unsigned[uint64](n)
		return errCount
	})
	g.Go(func() error {
		due, errCount := r.projects.MyDueTasks(gctx, ws, user, today, tomorrow)
		out.TasksOverdue, out.TasksDueToday = numbers.Unsigned[uint64](due.Overdue),
			numbers.Unsigned[uint64](due.DueToday)
		return errCount
	})
	g.Go(func() error {
		n, errCount := r.chats.UnreadMentions(gctx, ws, user)
		out.Mentions = numbers.Unsigned[uint64](n)
		return errCount
	})
	g.Go(func() error {
		c, errCount := r.documents.Counts(gctx, ws, documents.Viewer{User: user, Admin: admin}, today)
		out.ReviewsDue, out.RemindersDue = numbers.Unsigned[uint64](c.ReviewsDue),
			numbers.Unsigned[uint64](c.RemindersOverdue)
		return errCount
	})
	g.Go(func() error {
		n, errCount := r.notifications.UnreadCount(gctx, ws, user)
		out.NotificationsUnread = numbers.Unsigned[uint64](n)
		return errCount
	})
	if err = g.Wait(); err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterSummaryRoute registers GET /summary.
func (r *Resources) RegisterSummaryRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/summary",
		r.HandleGetSummary,
		route.WithResponse(http.StatusOK, &SummaryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "What needs the caller today, counted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Count what needs me")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Counts, in one call, what needs the caller in the session workspace: unanswered invitations, pages to review, overdue tasks and tasks due today (their day, in their time zone, else the workspace's), unread chat mentions, overdue reminders and unread notifications, each as its own route counts it. Calendars or chats off count 0.",
		)),
	)
}
