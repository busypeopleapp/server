package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// currentSprint is the path / query value designating the current sprint.
const currentSprint = "current"

// HandleGetSprints lists the sprints of a project, oldest first: every
// sprint up to the current one plus `upcoming` later ones. Any workspace
// member can, unless the project is private; empty while sprints are
// disabled.
func (r *Resources) HandleGetSprints(ctx context.Context, in GetSprintsInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}

	list := []SprintOutput{}
	var total int64
	if p.Sprints().Enabled {
		sprints, n, err := r.projects.ListSprints(ctx, in.ID, module.ListSprintsParams{
			Upcoming: in.Upcoming, Limit: in.Limit(), Offset: in.Offset(),
		})
		// Sprints turned off meanwhile: an empty list, like when disabled.
		if err != nil && !errors.Is(err, module.ErrSprintsDisabled) {
			return route.Response{}, fmt.Errorf("failed to list sprints: %w", err)
		}
		list = slicesteroid.Map(sprints, getSprintOutput)
		total = n
	}
	resp, restErr := route.MakePaginatedResponse(ctx, SprintsOutput{List: list}, int64(len(list)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetSprintsRoute registers GET /{id}/sprints.
func (r *Resources) RegisterGetSprintsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/sprints", r.HandleGetSprints,
		route.WithPagination(),
		route.WithPaginatedResponse(&SprintsOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Sprints of the project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project sprints")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the sprints of the project, oldest first: every sprint up to the current one plus the requested number of upcoming ones. Empty while the project has sprints disabled",
		)),
		route.WithScope("tasks:read"),
	)
}

// sprintSettingsParams converts the sprint settings of a project create
// or update input. Malformed values are 422s (the validator already
// restricts their shape).
func sprintSettingsParams(
	ctx context.Context,
	enabled *bool,
	startDay *string,
	lengthDays *int32,
	beginDate *string,
) (module.SprintSettingsParams, *resterrors.Error) {
	loc := locale.Get(ctx)
	params := module.SprintSettingsParams{Enabled: enabled, LengthDays: lengthDays}
	if startDay != nil && *startDay != "" {
		day, ok := weekdays[*startDay]
		if !ok {
			return params, sprintSettingsError(loc.Get("unknown sprint start day"))
		}
		params.StartDay = &day
	}
	if beginDate != nil && *beginDate != "" {
		date, err := time.Parse(sprintDateLayout, *beginDate)
		if err != nil {
			return params, sprintSettingsError(loc.Get("sprint begin date must be a YYYY-MM-DD date"))
		}
		params.BeginDate = &date
	}
	return params, nil
}

// weekdays maps the start day names of the API to [time.Weekday].
var weekdays = map[string]time.Weekday{
	"monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday, "thursday": time.Thursday,
	"friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday,
}

// sprintSettingsError is a 422 on the sprint settings with `detail`.
func sprintSettingsError(detail string) *resterrors.Error {
	restErr := resterrors.NewInvalidRequest(detail)
	restErr.FieldError("sprints", detail)
	return restErr
}

// projectSprintSettingsError maps an invalid-settings error of a project
// create or update; nil for any other error.
func projectSprintSettingsError(ctx context.Context, err error) *resterrors.Error {
	if errors.Is(err, module.ErrInvalidSprintSettings) {
		return sprintSettingsError(locale.Get(ctx).Get(
			"sprints need a start day, a length of 1 to 365 days and a begin date falling on the start day"))
	}
	return nil
}

// sprintLinkError maps the errors of planning a task (or filtering a
// board) by sprint to REST errors; nil for any other error.
func sprintLinkError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrSprintsDisabled):
		return resterrors.NewConflict(loc.Get("sprints are disabled for this project"))
	case errors.Is(err, module.ErrClosedSprint):
		return resterrors.NewInvalidRequest(loc.Get("the sprint is closed"))
	case errors.Is(err, module.ErrSprintOnSubTask):
		return resterrors.NewInvalidRequest(loc.Get("sub-tasks cannot be planned in a sprint"))
	case errors.Is(err, module.ErrInvalidSprint):
		return resterrors.NewInvalidRequest(loc.Get("sprint numbers start at 1"))
	}
	return nil
}

// planningError maps the milestone and sprint errors of a task write;
// nil for any other error.
func planningError(ctx context.Context, err error) *resterrors.Error {
	if restErr := milestoneLinkError(ctx, err); restErr != nil {
		return restErr
	}
	return sprintLinkError(ctx, err)
}

// parseSprintFilter reads the `sprint` values of the task list: numbers
// from 1, or "current" (the project's current sprint).
func parseSprintFilter(ctx context.Context, values []string, current int32) ([]int32, *resterrors.Error) {
	out := make([]int32, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == currentSprint {
			out = append(out, current)
			continue
		}
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 1 {
			return nil, resterrors.NewInvalidRequest(
				fmt.Sprintf("%s: %s", locale.Get(ctx).Get("sprint must be a number from 1 or current"), v))
		}
		out = append(out, int32(n))
	}
	return out, nil
}
