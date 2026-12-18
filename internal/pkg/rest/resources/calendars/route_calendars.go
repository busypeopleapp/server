package calendars

import (
	"context"
	"net/http"
	"time"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCalendars lists the caller's calendars.
func (r *Resources) HandleGetCalendars(ctx context.Context, in GetCalendarsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.calendars.Calendars(ctx, in.WorkspaceID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list calendars")
	}
	return calendarsResponse(list), nil
}

// HandleGetMemberCalendars lists a member's personal calendars.
func (r *Resources) HandleGetMemberCalendars(ctx context.Context, in MemberCalendarsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.calendars.MemberCalendars(ctx, in.WorkspaceID, in.User, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list a member's calendars")
	}
	return calendarsResponse(list), nil
}

// HandlePostCalendar creates a calendar.
func (r *Resources) HandlePostCalendar(ctx context.Context, in PostCalendarInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.CreateCalendar(ctx, in.WorkspaceID, module.CalendarParams{
		Name: in.Name, Color: in.Color, Visibility: visibility(in.Visibility), Shared: in.Shared,
		MembersCanEdit: in.MembersCanEdit, NoOverlap: in.NoOverlap, Description: in.Description,
	}, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "create a calendar")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getCalendarOutput(c)}, nil
}

// HandleGetCalendar reads a calendar.
func (r *Resources) HandleGetCalendar(ctx context.Context, in CalendarInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.Calendar(ctx, in.WorkspaceID, in.ID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read a calendar")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getCalendarOutput(c)}, nil
}

// HandlePatchCalendar changes a calendar.
func (r *Resources) HandlePatchCalendar(ctx context.Context, in PatchCalendarInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.UpdateCalendar(ctx, in.WorkspaceID, in.ID, module.UpdateCalendarParams{
		Name: in.Name, Color: in.Color, Visibility: visibility(in.Visibility),
		MembersCanEdit: in.MembersCanEdit, NoOverlap: in.NoOverlap, Description: in.Description,
	}, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "update a calendar")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getCalendarOutput(c)}, nil
}

// HandleDeleteCalendar deletes a calendar with its events.
func (r *Resources) HandleDeleteCalendar(ctx context.Context, in CalendarInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.DeleteCalendar(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "delete a calendar")
	}
	return nil, nil
}

// HandlePutPrefs adds a calendar to the caller's list, or changes how they
// show it.
func (r *Resources) HandlePutPrefs(ctx context.Context, in PutPrefsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.SetPrefs(ctx, in.WorkspaceID, in.ID, in.Hidden, in.Color, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "set calendar prefs")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getCalendarOutput(c)}, nil
}

// HandleDeletePrefs takes a calendar out of the caller's list.
func (r *Resources) HandleDeletePrefs(ctx context.Context, in CalendarInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.RemovePrefs(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "remove calendar prefs")
	}
	return nil, nil
}

// HandleGetStats reads the figures of a period of the caller's calendars.
func (r *Resources) HandleGetStats(ctx context.Context, in GetStatsInput) (route.Response, error) {
	start, err := time.Parse(time.DateOnly, in.Start)
	if err != nil {
		e := resterrors.NewInvalidRequest()
		e.FieldError("start", locale.Get(ctx).Get("give a date as YYYY-MM-DD"))
		return route.Response{}, e
	}
	stats, err := r.calendars.Stats(ctx, in.WorkspaceID, module.Period(in.Period), start, in.TimeZone,
		module.Actor{User: in.User.ID()})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "count a period")
	}
	return route.Response{StatusCode: http.StatusOK, Response: StatsOutput{
		Buckets: stats.Buckets, Events: numbers.Unsigned[uint](stats.Events), Hours: stats.Hours,
	}}, nil
}

// HandleGetNextFree finds the next slot when both a member and the caller
// are free.
func (r *Resources) HandleGetNextFree(ctx context.Context, in NextFreeInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	var minutes *int
	if in.Duration != 0 {
		minutes = new(int(in.Duration))
	}
	slot, err := r.calendars.NextFree(ctx, in.WorkspaceID, in.User, minutes, in.From, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "find a free slot")
	}
	return route.Response{StatusCode: http.StatusOK, Response: NextFreeOutput{
		Start: slot.Start, End: slot.End, Duration: slot.Minutes, SearchedUntil: slot.SearchedUntil,
	}}, nil
}

// RegisterGetStatsRoute registers GET /stats.
func (r *Resources) RegisterGetStatsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/stats",
		r.HandleGetStats,
		route.WithResponse(
			http.StatusOK,
			&StatsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The figures of the period"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Count a period")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Counts a week, month or year of the caller's own personal calendars, and of the invitations they accepted or answered tentatively: the occurrences overlapping it (cancelled ones left out), and the time busy timed ones take, overlaps counted once, clipped to the period, by local day (or month for a year). 422 for a month or year start that is not its first day, or an unknown time zone.",
		)),
	)
}

// RegisterGetNextFreeRoute registers GET /members/{user}/next-free.
func (r *Resources) RegisterGetNextFreeRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/members/{user}/next-free",
		r.HandleGetNextFree,
		route.WithResponse(
			http.StatusOK,
			&NextFreeOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The first slot when both are free, or none within 30 days"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Find the next slot when a member and the caller are free")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Finds the first slot when both a member of the workspace and the caller are free (the caller's own when they are the member), from now or from, within 30 days. A slot is free only without any event of either: every event of their personal calendars, free ones included, and every invitation they did not decline, unanswered ones included; repeating events expanded, cancelled ones left out. An all-day event takes its whole days in its owner's time zone (the workspace's when they have none). The slot lies within one working range of the workspace's schedule, in its time zone, and starts on a quarter of an hour; without any working range, any time counts. Only the slot is returned, never the events. 403 when the workspace does not have calendars, 404 for a user who is not a member, 422 for an invalid duration or from.",
		)),
	)
}

// RegisterGetCalendarsRoute registers GET /.
func (r *Resources) RegisterGetCalendarsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/",
		r.HandleGetCalendars,
		route.WithResponse(
			http.StatusOK,
			&CalendarsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's calendars"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List calendars")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the caller's calendars: their own (their default one first, created the first time), the shared calendars they subscribed to and those they manage (workspace admins), and the other members' calendars they subscribed to. Subscriptions decide this list and the calendars of CalDAV accounts only: reading a calendar's events, stats (own calendars and accepted invitations), invitations (in the default calendar) and .ics feeds do not depend on them. 403 when the workspace does not have calendars (workspace setting calendars.enabled).",
		)),
		route.WithScope("calendars:read"),
	)
}

// RegisterPostCalendarRoute registers POST /.
func (r *Resources) RegisterPostCalendarRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/", r.HandlePostCalendar,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &CalendarOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The calendar")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Creates a personal calendar of the caller (at most 10, the default one included), or a shared one of the workspace (workspace admins, at most 100).",
		)),
	)
}

// RegisterGetMemberCalendarsRoute registers GET /members/{user}.
func (r *Resources) RegisterGetMemberCalendarsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/members/{user}",
		r.HandleGetMemberCalendars,
		route.WithResponse(
			http.StatusOK,
			&CalendarsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The member's calendars"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a member's calendars")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists a member's personal calendars, as the caller sees them, to add one to their list (PUT /calendars/{id}/prefs).",
		)),
		route.WithScope("calendars:read"),
	)
}

// RegisterGetCalendarRoute registers GET /{id}.
func (r *Resources) RegisterGetCalendarRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}",
		r.HandleGetCalendar,
		route.WithResponse(http.StatusOK, &CalendarOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The calendar")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a calendar")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Reads a calendar, with what the caller may see and do"),
		),
		route.WithScope("calendars:read"),
	)
}

// RegisterPatchCalendarRoute registers PATCH /{id}.
func (r *Resources) RegisterPatchCalendarRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}", r.HandlePatchCalendar,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &CalendarOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The calendar")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes a calendar: its owner, or the workspace admins for a shared one, which alone has members_can_edit and no_overlap",
		)),
	)
}

// RegisterDeleteCalendarRoute registers DELETE /{id}.
func (r *Resources) RegisterDeleteCalendarRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}", r.HandleDeleteCalendar,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Calendar deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Deletes a calendar with its events: its owner, or the workspace admins for a shared one. A default calendar cannot be deleted (409).",
		)),
	)
}

// RegisterPutPrefsRoute registers PUT /{id}/prefs.
func (r *Resources) RegisterPutPrefsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/prefs", r.HandlePutPrefs,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &CalendarOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The calendar")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Show a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes how the caller shows a calendar: hidden, in their own color. It subscribes them to it when they had not (see PUT /calendars/{id}/subscription).",
		)),
	)
}

// RegisterDeletePrefsRoute registers DELETE /{id}/prefs.
func (r *Resources) RegisterDeletePrefsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/prefs", r.HandleDeletePrefs,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Unsubscribed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Stop showing a calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Same as DELETE /calendars/{id}/subscription: takes a calendar out of the caller's list, with their prefs",
		)),
	)
}

func calendarsResponse(list []module.Calendar) route.Response {
	out := make([]CalendarOutput, 0, len(list))
	for _, c := range list {
		out = append(out, getCalendarOutput(c))
	}
	return route.Response{StatusCode: http.StatusOK, Response: CalendarsOutput{List: out}}
}

func visibility(v *string) *repository.CalendarVisibility {
	if v == nil {
		return nil
	}
	return new(repository.CalendarVisibility(*v))
}
