package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetWorkHours reads the working hours of the session workspace.
func (r *Resources) HandleGetWorkHours(ctx context.Context, in GetWorkHoursInput) (route.Response, error) {
	wh, err := r.workHours.Get(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read working hours: %w", err)
	}
	out, err := getWorkHoursOutput(wh)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutWorkHours sets the working hours of the session workspace.
func (r *Resources) HandlePutWorkHours(ctx context.Context, in PutWorkHoursInput) (route.Response, error) {
	loc := locale.Get(ctx)
	field := func(name, message string) error {
		e := resterrors.NewInvalidRequest()
		e.FieldError(name, message)
		return e
	}
	var schedule workhours.Schedule
	data, err := json.Marshal(in.Schedule)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to encode a schedule: %w", err)
	}
	if err = json.Unmarshal(data, &schedule); err != nil {
		return route.Response{}, field(
			"schedule",
			loc.Get("give HH:MM ranges, in order and apart, by week day, at most 6 a day"),
		)
	}
	wh, err := r.workHours.Set(ctx, in.WorkspaceID, schedule, in.Exempt, in.User.ID())
	switch {
	case errors.Is(err, workhours.ErrInvalidSchedule):
		return route.Response{}, field(
			"schedule",
			loc.Get("give HH:MM ranges, in order and apart, by week day, at most 6 a day"),
		)
	case errors.Is(err, workhours.ErrInvalidExempt):
		return route.Response{}, field("exempt", loc.Get("exempt only active members of the workspace"))
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to set working hours: %w", err)
	}
	out, err := getWorkHoursOutput(wh)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetWorkHoursRoute registers GET /work-hours.
func (r *Resources) RegisterGetWorkHoursRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/work-hours", r.HandleGetWorkHours,
		route.WithResponse(http.StatusOK, &WorkHoursOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The working hours")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read the working hours")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads the working days and hours of the session workspace, in its time zone (Monday to Friday, 8:00 to 20:00 until set), what it refuses outside of them and the members exempt",
		)),
	)
}

// RegisterPutWorkHoursRoute registers PUT /work-hours.
func (r *Resources) RegisterPutWorkHoursRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/work-hours", r.HandlePutWorkHours,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &WorkHoursOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The working hours")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set the working hours")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Sets the working ranges of each week day (several a day, e.g. 08:00–12:00 and 14:00–20:00) and the members exempt from the restrictions, by a workspace admin. The time zone and the restrictions are workspace settings (PATCH /workspaces/settings).",
		)),
	)
}

// getWorkHoursOutput writes working hours in their REST form.
func getWorkHoursOutput(wh workhours.WorkHours) (WorkHoursOutput, error) {
	out := WorkHoursOutput{
		TimeZone: wh.TimeZone,
		Restrictions: WorkRestrictionsOutput{
			Calendar: wh.Restricted[workhours.Calendar],
			Calls:    wh.Restricted[workhours.Calls],
			Chat:     wh.Restricted[workhours.Chat],
		},
		Exempt: wh.Exempt,
	}
	if out.Exempt == nil {
		out.Exempt = []types.IDV7{}
	}
	data, err := json.Marshal(wh.Schedule)
	if err != nil {
		return WorkHoursOutput{}, fmt.Errorf("failed to encode a schedule: %w", err)
	}
	if err = json.Unmarshal(data, &out.Schedule); err != nil {
		return WorkHoursOutput{}, fmt.Errorf("failed to encode a schedule: %w", err)
	}
	return out, nil
}
