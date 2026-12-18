package calendars

import (
	"context"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetInvitations lists the caller's invitations in a date range,
// by answer.
func (r *Resources) HandleGetInvitations(ctx context.Context, in GetInvitationsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	var answers []repository.CalendarAnswer
	for v := range strings.SplitSeq(in.Answer, ",") {
		if v = strings.TrimSpace(v); v != "" {
			answers = append(answers, repository.CalendarAnswer(v))
		}
	}
	list, err := r.calendars.Invitations(ctx, in.WorkspaceID, *in.From, *in.To, answers, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list invitations")
	}
	out := make([]OccurrenceOutput, 0, len(list))
	for _, o := range list {
		out = append(out, r.occurrenceOutput(ctx, o))
	}
	return route.Response{StatusCode: http.StatusOK, Response: OccurrencesOutput{List: out}}, nil
}

// RegisterGetInvitationsRoute registers GET /invitations.
func (r *Resources) RegisterGetInvitationsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/invitations", r.HandleGetInvitations,
		route.WithResponse(http.StatusOK, &OccurrencesOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "My invitations")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my invitations")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the occurrences in a range (from, to, at most 366 days) of the events the caller is invited to, by start, with the whole event and their answer to each occurrence (series expanded, an occurrence answered on its own with that answer). answer keeps those answered so: needs_action (not answered yet), accepted, tentative, declined, several comma-separated. Cancelled events are left out; those removed from the calendar are declined ones.",
		)),
		route.WithScope("calendars:read"),
	)
}
