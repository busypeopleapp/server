package calendars

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetEvents reads a calendar's events in a date range.
func (r *Resources) HandleGetEvents(ctx context.Context, in GetEventsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.calendars.Events(ctx, in.WorkspaceID, in.ID, *in.From, *in.To, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list events")
	}
	out := make([]OccurrenceOutput, 0, len(list))
	for _, o := range list {
		out = append(out, r.occurrenceOutput(ctx, o))
	}
	return route.Response{StatusCode: http.StatusOK, Response: OccurrencesOutput{List: out}}, nil
}

// HandlePostEvent adds an event to a calendar.
func (r *Resources) HandlePostEvent(ctx context.Context, in PostEventInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	if len(in.ExternalAttendees) > 0 {
		if err = auth.RefuseIntegration(ctx); err != nil {
			return route.Response{}, err
		}
	}
	e, err := r.calendars.CreateEvent(ctx, in.WorkspaceID, in.ID, module.EventParams{
		Title: in.Title, Description: in.Description, Location: in.Location, Start: *in.Start, End: *in.End,
		TimeZone: in.TimeZone, AllDay: in.AllDay, Busy: in.Busy, Private: in.Private,
		Status: repository.CalendarEventStatus(in.Status), Recurrence: in.Recurrence, Attendees: in.Attendees,
		CallEnabled: in.CallEnabled,
		External:    externalInvites(in.ExternalAttendees),
	}, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "create an event")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: r.eventOutput(ctx, e)}, nil
}

// HandleGetEvent reads an event.
func (r *Resources) HandleGetEvent(ctx context.Context, in EventInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	e, err := r.calendars.Event(ctx, in.WorkspaceID, in.ID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read an event")
	}
	return route.Response{StatusCode: http.StatusOK, Response: r.eventOutput(ctx, e)}, nil
}

// HandlePatchEvent changes an event, a series or some of its occurrences.
func (r *Resources) HandlePatchEvent(ctx context.Context, in PatchEventInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	params := module.UpdateEventParams{
		Title: in.Title, Description: in.Description, Location: in.Location, Start: in.Start, End: in.End,
		TimeZone: in.TimeZone, AllDay: in.AllDay, Busy: in.Busy, Private: in.Private, Recurrence: in.Recurrence,
		Attendees: in.Attendees, CallEnabled: in.CallEnabled,
	}
	if in.ExternalAttendees != nil {
		if err = auth.RefuseIntegration(ctx); err != nil {
			return route.Response{}, err
		}
		params.External = new(externalInvites(*in.ExternalAttendees))
	}
	if err = r.refuseLettingIn(ctx, in, a); err != nil {
		return route.Response{}, err
	}
	if in.Status != nil {
		params.Status = new(repository.CalendarEventStatus(*in.Status))
	}
	e, err := r.calendars.UpdateEvent(ctx, in.WorkspaceID, in.ID, module.Scope(in.Scope), in.Occurrence, params, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "update an event")
	}
	return route.Response{StatusCode: http.StatusOK, Response: r.eventOutput(ctx, e)}, nil
}

// refuseLettingIn refuses an integration turning on the call of an event
// people from outside the workspace are invited to, whom it would let in:
// it may not invite them either.
func (r *Resources) refuseLettingIn(ctx context.Context, in PatchEventInput, a module.Actor) error {
	if !auth.IsIntegration(ctx) || in.CallEnabled == nil || !*in.CallEnabled {
		return nil
	}
	e, err := r.calendars.Event(ctx, in.WorkspaceID, in.ID, a)
	if err != nil {
		return handleErr(ctx, err, "read an event")
	}
	if e.CallEnabled || len(e.External) == 0 {
		return nil
	}
	return auth.RefuseIntegration(ctx)
}

// HandleDeleteEvent deletes an event, a series or some of its occurrences.
func (r *Resources) HandleDeleteEvent(ctx context.Context, in DeleteEventInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.DeleteEvent(ctx, in.WorkspaceID, in.ID, module.Scope(in.Scope), in.Occurrence, a); err != nil {
		return nil, handleErr(ctx, err, "delete an event")
	}
	return nil, nil
}

// HandlePutAnswer answers an invitation.
func (r *Resources) HandlePutAnswer(ctx context.Context, in PutAnswerInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	e, err := r.calendars.Answer(ctx, in.WorkspaceID, in.ID, in.Occurrence,
		repository.CalendarAnswer(in.Answer), in.Comment, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "answer an invitation")
	}
	return route.Response{StatusCode: http.StatusOK, Response: r.eventOutput(ctx, e)}, nil
}

// HandleDeleteAnswer takes an invitation out of the caller's calendar.
func (r *Resources) HandleDeleteAnswer(ctx context.Context, in EventInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.RemoveInvitation(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "remove an invitation")
	}
	return nil, nil
}

// HandleGetProjectEvents reads a project's calendar in a date range.
func (r *Resources) HandleGetProjectEvents(ctx context.Context, in GetProjectEventsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.calendars.ProjectEvents(ctx, in.WorkspaceID, in.Project, *in.From, *in.To, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read a project calendar")
	}
	out := make([]ProjectItemOutput, 0, len(list))
	for _, p := range list {
		out = append(out, getProjectItemOutput(p))
	}
	return route.Response{StatusCode: http.StatusOK, Response: ProjectItemsOutput{List: out}}, nil
}

// RegisterGetEventsRoute registers GET /{id}/events.
func (r *Resources) RegisterGetEventsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/events", r.HandleGetEvents,
		route.WithResponse(http.StatusOK, &OccurrencesOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The events")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a calendar's events")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the events of a calendar in [from, to), at most 366 days, series expanded into their occurrences (at most 5000), by start. On a private calendar, and for private events, others get busy slots only (no details; free and cancelled ones left out).",
		)),
		route.WithScope("calendars:read"),
	)
}

// RegisterPostEventRoute registers POST /{id}/events.
func (r *Resources) RegisterPostEventRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/events", r.HandlePostEvent,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &EventOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The event")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add an event")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds an event, or a series with a repeat rule, to a calendar the caller may edit, and invites members and people from outside the workspace, by email (external_attendees; not with an integration's token). 409 when a calendar refusing overlaps already has a busy event at that time.",
		)),
		route.WithScope("calendars:write"),
	)
}

// RegisterGetEventRoute registers GET /events/{id}.
func (r *Resources) RegisterGetEventRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/events/{id}", r.HandleGetEvent,
		route.WithResponse(http.StatusOK, &EventOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The event")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an event")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads an event, a series or an occurrence changed on its own; masked for a private event the caller does not manage, 404 on a calendar the caller sees only busy slots of",
		)),
		route.WithScope("calendars:read"),
	)
}

// RegisterPatchEventRoute registers PATCH /events/{id}.
func (r *Resources) RegisterPatchEventRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/events/{id}", r.HandlePatchEvent,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &EventOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The changed event")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change an event")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes an event. For a series, scope tells what changes: all (default), one occurrence (named by occurrence, its original start), or it and the following ones (a new series, returned). Times given are the target's. Changing the times or rule of a whole series drops its skipped and changed occurrences.",
		)),
		route.WithScope("calendars:write"),
	)
}

// RegisterDeleteEventRoute registers DELETE /events/{id}.
func (r *Resources) RegisterDeleteEventRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/events/{id}", r.HandleDeleteEvent,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Event deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete an event")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Deletes an event. For a series, scope tells what goes: all (default), one occurrence (named by occurrence), or it and the following ones",
		)),
	)
}

// RegisterPutAnswerRoute registers PUT /events/{id}/answer.
func (r *Resources) RegisterPutAnswerRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/events/{id}/answer", r.HandlePutAnswer,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &EventOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The event")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Answer an invitation")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Answers an event the caller is invited to: accepted, tentative or declined, with a comment; for all of it, or for the occurrence of a series named by occurrence. Accepted and tentative make the caller's default calendar busy. 403 when not invited.",
		)),
		route.WithScope("calendars:write"),
	)
}

// RegisterDeleteAnswerRoute registers DELETE /events/{id}/answer.
func (r *Resources) RegisterDeleteAnswerRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/events/{id}/answer", r.HandleDeleteAnswer,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Invitation removed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove an invitation")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Takes an event the caller is invited to out of their calendar: it declines it. Answering again shows it again.",
		)),
		route.WithScope("calendars:write"),
	)
}

// RegisterGetProjectEventsRoute registers GET /projects/{project}/events.
func (r *Resources) RegisterGetProjectEventsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/projects/{project}/events",
		r.HandleGetProjectEvents,
		route.WithResponse(
			http.StatusOK,
			&ProjectItemsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The project calendar"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a project calendar")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads a project's calendar in [from, to), at most 366 days: its milestones' and tasks' due dates and its sprints, those it has enabled. Read-only: it changes with the project. Any member reads a public project's, its members and the workspace admins a private one's.",
		)),
		route.WithScope("calendars:read"),
	)
}

// externalInvites reads who is invited by email.
func externalInvites(list []ExternalAttendeeInput) []module.ExternalInvite {
	return slicesteroid.Map(list, func(a ExternalAttendeeInput) module.ExternalInvite {
		return module.ExternalInvite{Email: a.Email, CanJoinCall: a.CanJoinCall}
	})
}
