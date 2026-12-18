package home

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

const (
	// PulseProjects is how many projects Pulse lists.
	PulseProjects = 10
	// PulseCacheTTL is how long a member's Pulse figures are kept: Pulse is
	// read often, and may lag that much.
	PulseCacheTTL = 30 * time.Second
	// pulseWeekStart is the first day of Pulse's week, until members and
	// workspaces choose theirs.
	pulseWeekStart = time.Monday
)

// HandleGetPulse gives the Pulse figures of the session workspace for the
// caller, read in parallel and cached [PulseCacheTTL].
func (r *Resources) HandleGetPulse(ctx context.Context, in PulseInput) (route.Response, error) {
	user, ws := in.User.ID(), in.WorkspaceID
	var out PulseOutput
	err := r.store.Once(ctx, fmt.Sprintf("home:pulse:%s:%s", ws, user), &out, PulseCacheTTL,
		func(ctx context.Context) (any, error) { return r.pulse(ctx, in, ws, user) })
	if err != nil {
		return route.Response{}, err
	}
	if out.Projects == nil {
		out.Projects = []PulseProjectOutput{}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterPulseRoute registers GET /pulse.
func (r *Resources) RegisterPulseRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/pulse",
		r.HandleGetPulse,
		route.WithResponse(http.StatusOK, &PulseOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The Pulse figures")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get the Pulse figures")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Gives, in one call, the figures of the session workspace for the caller: open tasks and tasks done this week in their projects not archived (the week starts on Monday, in their time zone, else the workspace's), pages in review they can open, their calendar occurrences this week as GET /calendars/stats counts them (0 when calendars are off), and their 10 most recently active projects with their current sprint (null while sprints are off). Cached 30 seconds.",
		)),
	)
}

// pulse reads the Pulse figures, their sources in parallel.
func (r *Resources) pulse(ctx context.Context, in PulseInput, ws, user types.IDV7) (PulseOutput, error) {
	admin, err := in.Workspace.IsAdmin(ctx, user)
	if err != nil {
		return PulseOutput{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	loc, err := r.workHours.Location(ctx, ws, in.User.TimeZone())
	if err != nil {
		return PulseOutput{}, err
	}
	now := time.Now()
	weekStart, weekEnd := workhours.Week(now, loc, pulseWeekStart)
	today, _ := workhours.Day(now, loc)

	out := PulseOutput{}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		figures, errPulse := r.projects.Pulse(gctx, ws, user, weekStart, weekEnd, PulseProjects)
		if errPulse != nil {
			return errPulse
		}
		out.OpenTasks = numbers.Unsigned[uint64](figures.OpenTasks)
		out.DoneThisWeek = numbers.Unsigned[uint64](figures.DoneThisWeek)
		out.Projects = make([]PulseProjectOutput, 0, len(figures.Projects))
		for _, p := range figures.Projects {
			item := PulseProjectOutput{
				ID: p.ID, Name: p.Name, Slug: p.Slug, OpenedTasksCount: numbers.Unsigned[uint64](p.OpenTasks),
			}
			if p.Sprint != nil {
				item.Sprint = &PulseSprintOutput{
					Number:         numbers.Unsigned[uint32](p.Sprint.Number),
					StartDate:      p.Sprint.StartDate.Format(time.DateOnly),
					EndDate:        p.Sprint.EndDate.Format(time.DateOnly),
					DoneTasksCount: numbers.Unsigned[uint64](p.Sprint.DoneTasksCount),
					TasksCount:     numbers.Unsigned[uint64](p.Sprint.TasksCount),
				}
			}
			out.Projects = append(out.Projects, item)
		}
		return nil
	})
	g.Go(func() error {
		counts, errCount := r.documents.Counts(gctx, ws, documents.Viewer{User: user, Admin: admin}, today)
		out.ReviewsWaiting = numbers.Unsigned[uint64](counts.InReview)
		return errCount
	})
	g.Go(func() error {
		stats, errStats := r.calendars.Stats(gctx, ws, calendars.PeriodWeek, weekStart, loc.String(),
			calendars.Actor{User: user, WorkspaceAdmin: admin})
		if errors.Is(errStats, calendars.ErrDisabled) {
			return nil
		}
		out.EventsThisWeek = numbers.Unsigned[uint64](stats.Events)
		return errStats
	})
	if err = g.Wait(); err != nil {
		return PulseOutput{}, err
	}
	return out, nil
}
