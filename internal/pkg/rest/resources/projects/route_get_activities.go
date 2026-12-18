package projects

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetActivities returns the recent activities of a project,
// newest first. Available to any active member of the workspace
// owning the project — same visibility as `GET /projects/{id}/members`.
//
// Query parameters:
//   - `subject`: optional, restricts to one of `task` / `sub_task` /
//     `milestone`. Unknown values produce a 422 rather than silently
//     filtering to nothing.
//   - `subject_id`: optional UUIDv7; restricts to one entity. Without
//     `subject`, it takes all of the entity's activities: a task moved
//     under a parent, or out of one, has both `task` and `sub_task`
//     ones. UUIDs are globally unique, and Postgres skip-scans the
//     `(subject, subject_id, id)` index over the few subjects.
//   - `since`: optional UUIDv7; only activities strictly newer than
//     that id are returned. Combined with the `Range` header this
//     becomes the "fetch what I missed" endpoint.
//   - `since_date`: optional RFC3339 timestamp; only activities created
//     at or after it are returned. Applies together with `since` when
//     both are set.
func (r *Resources) HandleGetActivities(ctx context.Context, in GetActivitiesInput) (route.Response, error) {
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
	params := module.ListActivitiesParams{
		Project:   filter.Project,
		Subject:   filter.Subject,
		SubjectID: filter.SubjectID,
		Since:     filter.Since,
		SinceDate: filter.SinceDate,
		Limit:     in.Limit(),
		Offset:    in.Offset(),
	}

	res, total, err := r.projects.ListActivities(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list project activities: %w", err)
	}

	list := slicesteroid.Map(res, getProjectActivityOutput)
	apps := r.apps.Outputs(ctx, slicesteroid.Map(res, func(a module.Activity) *viaapp.Mark { return a.ViaApp })...)
	for k := range list {
		list[k].ViaApp = apps[k]
	}
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		ProjectActivitiesOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetActivitiesRoute registers GET /{id}/activities.
func (r *Resources) RegisterGetActivitiesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/activities",
		r.HandleGetActivities,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&ProjectActivitiesOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Project activities feed"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project activities")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns recent activities of a project, newest first; optionally filtered by subject, a since-id and a since-date",
			),
		),
		route.WithScope("tasks:read"),
	)
}

// activitiesFilter validates and converts the activity filters shared by
// GET /{id}/activities and GET /{id}/activities_count. An unknown
// `subject`, or a `subject_id` without `subject`, is rejected with a 422.
func activitiesFilter(
	ctx context.Context,
	project types.IDV7,
	subject string,
	subjectID, since types.NullIDV7,
	sinceDate *time.Time,
) (module.CountActivitiesParams, *resterrors.Error) {
	loc := locale.Get(ctx)
	filter := module.CountActivitiesParams{Project: project, SinceDate: sinceDate}
	if subject != "" {
		subj := repository.ProjectActivitySubject(subject)
		if !subj.Valid() {
			return filter, resterrors.NewInvalidRequest(loc.Get("invalid subject filter"))
		}
		filter.Subject = &subj
	}
	if subjectID.Valid {
		filter.SubjectID = &subjectID.IDV7
	}
	if since.Valid {
		// Copy out of the NullIDV7 wrapper: nil distinguishes "no filter"
		// from a zero IDV7.
		filter.Since = &since.IDV7
	}
	return filter, nil
}
