package mcp

import (
	"context"
	"errors"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
)

// UpdateSprintSettingsInput changes how a project plans in sprints: only
// the fields given.
type UpdateSprintSettingsInput struct {
	Project    string  `json:"project"               jsonschema:"the project's id"`
	Enabled    *bool   `json:"enabled,omitempty"     jsonschema:"turn sprints on, with start_day, length_days and begin_date unless set before, or off: off hides the sprints and the tasks' planning in them, deleting nothing, and on again brings them back"`
	StartDay   *string `json:"start_day,omitempty"   jsonschema:"the day of the week sprints start on: monday to sunday; begin_date's day when only begin_date is given"`
	LengthDays *int32  `json:"length_days,omitempty" jsonschema:"how many days a sprint lasts, 1 to 365; it moves the dates of every sprint, past ones included"`
	BeginDate  *string `json:"begin_date,omitempty"  jsonschema:"the first day of sprint 1 (YYYY-MM-DD), on start_day; it moves the dates of every sprint, past ones included"`
}

// SprintSettings is how a project plans in sprints.
type SprintSettings struct {
	Enabled    bool    `json:"enabled"                  jsonschema:"whether the project plans its tasks in sprints"`
	StartDay   string  `json:"start_day,omitempty"      jsonschema:"the day of the week sprints start on"`
	LengthDays int32   `json:"length_days,omitempty"    jsonschema:"how many days a sprint lasts"`
	BeginDate  string  `json:"begin_date,omitempty"     jsonschema:"the first day of sprint 1 (YYYY-MM-DD)"`
	Current    *Sprint `json:"current_sprint,omitempty" jsonschema:"the current sprint, while sprints are on"`
}

// registerSprintTools adds the tools that change a project's sprints:
// closing the current one, and their settings.
func (h *Handler) registerSprintTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "close_sprint",
		title: "Close the current sprint",
		description: "Closes the current sprint of a project that uses sprints: its open tasks move to the next " +
			"sprint, which becomes current; completed and archived tasks stay in the closed one. Only it moves " +
			"the current sprint, even once its end date has passed. It cannot be undone. Project and workspace admins only. Returns the new current sprint.",
		write:       true,
		destructive: true,
	}, h.closeSprint)
	addTool(h, full, read, toolSpec{
		name:  "update_sprint_settings",
		title: "Update sprint settings",
		description: "Turns sprints on or off in a project, or changes them: sprints are not created one by " +
			"one, they follow from these settings (sprint n starts (n-1) lengths after begin_date), and " +
			"close_sprint moves to the next one. Off hides them and deletes nothing. Changing the length or " +
			"the begin date moves the dates of every sprint, past ones included, but not which one is current: " +
			"the current sprint may then have ended, until close_sprint moves on. Only the fields given " +
			"change. Project and workspace admins only. Returns the settings and the current sprint.",
		write:       true,
		destructive: true,
	}, h.updateSprintSettings)
}

func (h *Handler) closeSprint(ctx context.Context, c *Caller, in ProjectInput) (Sprint, *oauth.Target, error) {
	p, err := h.adminProject(ctx, c, in.Project)
	if err != nil {
		return Sprint{}, nil, err
	}
	s, err := h.projects.CloseSprint(ctx, p.ID(), new(c.User.ID()))
	if err != nil {
		return Sprint{}, nil, projectError(err)
	}
	return sprintOut(s), projectTarget(p), nil
}

func (h *Handler) updateSprintSettings(
	ctx context.Context,
	c *Caller,
	in UpdateSprintSettingsInput,
) (SprintSettings, *oauth.Target, error) {
	if in.Enabled == nil && in.StartDay == nil && in.LengthDays == nil && in.BeginDate == nil {
		return SprintSettings{}, nil, Invalid("nothing to change: give enabled, start_day, length_days or begin_date")
	}
	params, err := sprintSettingsParams(in)
	if err != nil {
		return SprintSettings{}, nil, err
	}
	p, err := h.adminProject(ctx, c, in.Project)
	if err != nil {
		return SprintSettings{}, nil, err
	}
	if err = checkSprintStartDay(p.Sprints(), params); err != nil {
		return SprintSettings{}, nil, err
	}
	p, err = h.projects.Update(ctx, p.ID(), projects.UpdateParams{Sprints: params, Admin: new(c.User.ID())})
	if err != nil {
		return SprintSettings{}, nil, sprintSettingsError(err)
	}
	out := sprintSettingsOut(p.Sprints())
	if out.Enabled {
		s, serr := h.projects.GetSprint(ctx, p.ID(), p.Sprints().Current)
		if serr != nil {
			return SprintSettings{}, nil, projectError(serr)
		}
		out.Current = new(sprintOut(s))
	}
	return out, projectTarget(p), nil
}

// sprintSettingsParams reads update_sprint_settings' fields; a begin date
// alone sets the start day too.
func sprintSettingsParams(in UpdateSprintSettingsInput) (projects.SprintSettingsParams, error) {
	params := projects.SprintSettingsParams{Enabled: in.Enabled, LengthDays: in.LengthDays}
	if in.StartDay != nil {
		day, ok := weekdays[strings.ToLower(strings.TrimSpace(*in.StartDay))]
		if !ok {
			return params, Invalid("start_day is a day of the week, monday to sunday: %q", *in.StartDay)
		}
		params.StartDay = &day
	}
	if in.BeginDate != nil {
		date, err := time.Parse(sprintDateLayout, strings.TrimSpace(*in.BeginDate))
		if err != nil {
			return params, Invalid("begin_date is a date, YYYY-MM-DD: %q", *in.BeginDate)
		}
		params.BeginDate = &date
		if params.StartDay == nil {
			params.StartDay = new(date.Weekday())
		}
	}
	return params, nil
}

// checkSprintStartDay refuses a start day that the begin date, given or
// kept, does not fall on.
func checkSprintStartDay(current projects.SprintSettings, params projects.SprintSettingsParams) error {
	day, begin := params.StartDay, params.BeginDate
	if day == nil {
		day = current.StartDay
	}
	if begin == nil {
		begin = current.BeginDate
	}
	if day == nil || begin == nil || begin.Weekday() == *day {
		return nil
	}
	if params.BeginDate == nil {
		return Invalid("start_day %s does not match the begin date %s, a %s: give a begin_date on a %s too",
			weekdayName(*day), begin.Format(sprintDateLayout), weekdayName(begin.Weekday()), weekdayName(*day))
	}
	return Invalid("begin_date %s is a %s, not a %s: sprints begin on their start day; give begin_date alone "+
		"to start them on its day", begin.Format(sprintDateLayout), weekdayName(begin.Weekday()), weekdayName(*day))
}

// sprintSettingsOut writes a project's sprint settings, without the
// current sprint.
func sprintSettingsOut(s projects.SprintSettings) SprintSettings {
	out := SprintSettings{Enabled: s.Enabled}
	if s.StartDay != nil {
		out.StartDay = weekdayName(*s.StartDay)
	}
	if s.LengthDays != nil {
		out.LengthDays = *s.LengthDays
	}
	if s.BeginDate != nil {
		out.BeginDate = s.BeginDate.Format(sprintDateLayout)
	}
	return out
}

// sprintSettingsError tells the app why sprint settings were refused, or
// keeps an unexpected error to log.
func sprintSettingsError(err error) error {
	if errors.Is(err, projects.ErrInvalidSprintSettings) {
		return Invalid("sprints need a start day, a length of 1 to %d days and a begin date: give the ones the "+
			"project does not have yet (see list_sprints)", projects.MaxSprintLengthDays)
	}
	return projectError(err)
}

// weekdayName is how tools write a day of the week.
func weekdayName(d time.Weekday) string {
	return strings.ToLower(d.String())
}

// weekdays are the days start_day takes.
var weekdays = map[string]time.Weekday{
	"monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday, "thursday": time.Thursday,
	"friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday,
}

// sprintDateLayout is how sprint settings write dates.
const sprintDateLayout = time.DateOnly
