package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetActivitiesCount returns the number of activities of a project
// matching the filters. Same visibility and query parameters as
// [Resources.HandleGetActivities] (`subject`, `subject_id`, `since`,
// `since_date`, with the same validation), without pagination.
func (r *Resources) HandleGetActivitiesCount(ctx context.Context, in GetActivitiesCountInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}

	filter, restErr := activitiesFilter(ctx, in.ID, in.Subject, in.SubjectID, in.Since, in.SinceDate)
	if restErr != nil {
		return route.Response{}, restErr
	}

	count, err := r.projects.CountActivities(ctx, filter)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to count project activities: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   ProjectActivitiesCountOutput{Count: numbers.Unsigned[uint64](count)},
	}, nil
}

// RegisterGetActivitiesCountRoute registers GET /{id}/activities_count.
func (r *Resources) RegisterGetActivitiesCountRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/activities_count",
		r.HandleGetActivitiesCount,
		route.WithResponse(
			http.StatusOK,
			&ProjectActivitiesCountOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Project activities count"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Count project activities")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the number of activities of a project, with the same filters as the activities feed and no pagination",
			),
		),
		route.WithScope("tasks:read"),
	)
}
