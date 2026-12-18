package calendars

import (
	"context"
	"time"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// CalendarOutput is a calendar, as the caller sees it.
type CalendarOutput struct {
	ID             types.IDV7  `json:"id"                    validate:"required"`
	Kind           string      `json:"kind"                  validate:"required,oneof=personal shared" description:"personal or shared"`
	Owner          *types.IDV7 `json:"owner,omitempty"                                                 description:"Owner of a personal calendar"`
	Name           *string     `json:"name"                                                            description:"Name; null for a default calendar never renamed (show your own Default) and for another member's private calendar"`
	Color          string      `json:"color,omitempty"                                                 description:"Color, #rrggbb"`
	Default        bool        `json:"default"                                                         description:"The owner's default calendar, which cannot be deleted"`
	Visibility     string      `json:"visibility"            validate:"required,oneof=public private"  description:"public (members see its events) or private (members see only when it is busy)"`
	MembersCanEdit bool        `json:"members_can_edit"                                                description:"Shared calendars: every member may change its events"`
	NoOverlap      bool        `json:"no_overlap"                                                      description:"Shared calendars: busy events cannot overlap"`
	Access         string      `json:"access"                validate:"required,oneof=full busy"       description:"What the caller sees of its events: full, or busy (only when it is busy)"`
	CanEdit        bool        `json:"can_edit"                                                        description:"The caller may change its events"`
	CanManage      bool        `json:"can_manage"                                                      description:"The caller may change or delete the calendar"`
	Hidden         bool        `json:"hidden"                                                          description:"The caller hides it from their view"`
	Subscribed     bool        `json:"subscribed"                                                      description:"In the caller's list by their choice (always for their own calendars); shared calendars they manage are listed without it"`
	Description    string      `json:"description,omitempty"                                           description:"Description, if any; none for another member's private calendar"`
	PrefColor      string      `json:"pref_color,omitempty"                                            description:"The caller's own color for it"`
	CreatedAt      time.Time   `json:"created_at"            validate:"required"`
	UpdatedAt      time.Time   `json:"updated_at"            validate:"required"`
}

// CalendarsOutput is a list of calendars.
//
//nolint:revive // Name convention for resources
type CalendarsOutput struct {
	List []CalendarOutput `json:"list" validate:"required" description:"The calendars"`
}

// EventOutput is an event, a series or an occurrence changed on its own.
type EventOutput struct {
	ID                types.IDV7               `json:"id"                           validate:"required"`
	Calendar          types.IDV7               `json:"calendar"                     validate:"required"`
	UID               string                   `json:"uid"                          validate:"required"                                     description:"iCalendar UID, shared by a series and its changed occurrences"`
	Series            *types.IDV7              `json:"series,omitempty"                                                                     description:"For an occurrence changed on its own: its series"`
	RecurrenceID      *time.Time               `json:"recurrence_id,omitempty"                                                              description:"For an occurrence changed on its own: its original start"`
	Start             time.Time                `json:"start"                        validate:"required"`
	End               time.Time                `json:"end"                          validate:"required"                                     description:"End, excluded"`
	TimeZone          string                   `json:"time_zone"                    validate:"required"                                     description:"IANA time zone a series repeats in"`
	AllDay            bool                     `json:"all_day"                                                                              description:"An all-day event: start and end at midnight UTC"`
	Busy              bool                     `json:"busy"                                                                                 description:"Makes the calendar busy"`
	Private           bool                     `json:"private"                                                                              description:"Shown as a busy slot only, to anyone but who manages the calendar"`
	Masked            bool                     `json:"masked"                                                                               description:"Title, description and place left out: a private event the caller does not manage"`
	Status            string                   `json:"status"                       validate:"required,oneof=confirmed tentative cancelled"`
	Recurrence        string                   `json:"recurrence,omitempty"                                                                 description:"RFC 5545 repeat rule of a series"`
	ExDates           []time.Time              `json:"exdates,omitempty"                                                                    description:"Occurrences of the series it skips"`
	Title             string                   `json:"title"`
	Description       string                   `json:"description"`
	Location          string                   `json:"location"`
	CallEnabled       bool                     `json:"call_enabled"                                                                         description:"It has a call, each occurrence its own (false when masked)"`
	Revision          uint32                   `json:"revision"                                                                             description:"Number of changes"`
	CreatedBy         *types.IDV7              `json:"created_by,omitempty"                                                                 description:"The organizer"`
	Attendees         []AttendeeOutput         `json:"attendees,omitempty"                                                                  description:"Who is invited, with their answers; for the organizer, the attendees and who manages the calendar"`
	OccurrenceAnswers []OccurrenceAnswerOutput `json:"occurrence_answers,omitempty"                                                         description:"Answers to single occurrences of a series"`
	ExternalAttendees []ExternalAttendeeOutput `json:"external_attendees,omitempty"                                                         description:"Who is invited by email, with their answers; for who sees the attendees, on occurrences too"`
	CreatedAt         time.Time                `json:"created_at"                   validate:"required"`
	UpdatedAt         time.Time                `json:"updated_at"                   validate:"required"`
	CreatedViaApp     *viaapprest.ViaAppOutput `json:"created_via_app"                                                                      description:"The AI app the event was created with, through MCP; null when a member created it in BusyPeople"`
	UpdatedViaApp     *viaapprest.ViaAppOutput `json:"updated_via_app"                                                                      description:"The AI app of the event's last change, through MCP; null when a member made it in BusyPeople"`
}

// EventCallOutput is the call of an event, or of an occurrence of a series.
type EventCallOutput struct {
	State    string                `json:"state"     validate:"required,oneof=early open ongoing over" description:"early (not open yet), open (nobody is in it: it may start), ongoing, or over (it takes nobody any more)"`
	OpensAt  time.Time             `json:"opens_at"  validate:"required"                               description:"From when it takes people: 15 minutes before the start"`
	ClosesAt time.Time             `json:"closes_at" validate:"required"                               description:"Until when: 12 hours after the end"`
	Call     *callsrest.CallOutput `json:"call"                                                        description:"The call going on; null without one"`
}

// AttendeeOutput is someone invited to an event.
type AttendeeOutput struct {
	User       types.IDV7 `json:"user"                  validate:"required"`
	Answer     string     `json:"answer"                validate:"required,oneof=needs_action accepted tentative declined" description:"needs_action (not answered yet), accepted, tentative or declined"`
	Comment    string     `json:"comment,omitempty"                                                                        description:"Their note"`
	AnsweredAt *time.Time `json:"answered_at,omitempty"`
	Hidden     bool       `json:"hidden,omitempty"                                                                         description:"They removed the invitation from their calendar (declining it)"`
}

// ExternalAttendeeOutput is someone invited to an event by email, without
// an account in the workspace.
type ExternalAttendeeOutput struct {
	ID          types.IDV7 `json:"id"                    validate:"required"`
	Email       string     `json:"email"                 validate:"required"`
	Answer      string     `json:"answer"                validate:"required,oneof=needs_action accepted tentative declined" description:"Their answer to all of the event"`
	Comment     string     `json:"comment,omitempty"                                                                        description:"Their note"`
	AnsweredAt  *time.Time `json:"answered_at,omitempty"`
	CanJoinCall *bool      `json:"can_join_call"                                                                            description:"The organizer's choice; null without one: everyone joins while nobody is chosen and they are 5 at most, and nobody otherwise"`
	JoinsCall   bool       `json:"joins_call"                                                                               description:"They may join the event's call, as long as the workspace has guest access"`
}

// OccurrenceAnswerOutput is an answer to one occurrence of a series.
type OccurrenceAnswerOutput struct {
	User       types.IDV7 `json:"user"                  validate:"required"`
	Occurrence time.Time  `json:"occurrence"            validate:"required"                                                description:"Original start of the occurrence"`
	Answer     string     `json:"answer"                validate:"required,oneof=needs_action accepted tentative declined"`
	Comment    string     `json:"comment,omitempty"`
	AnsweredAt *time.Time `json:"answered_at,omitempty"`
}

// OccurrenceOutput is an event, or an occurrence of a series, in a range.
type OccurrenceOutput struct {
	Event        types.IDV7   `json:"event"                   validate:"required"                                     description:"The event: the series, or the occurrence changed on its own"`
	Series       *types.IDV7  `json:"series,omitempty"                                                                description:"The series it is an occurrence of"`
	RecurrenceID *time.Time   `json:"recurrence_id,omitempty"                                                         description:"Original start of the occurrence: what one and following changes name"`
	Start        time.Time    `json:"start"                   validate:"required"`
	End          time.Time    `json:"end"                     validate:"required"                                     description:"End, excluded"`
	AllDay       bool         `json:"all_day"`
	Busy         bool         `json:"busy"`
	Status       string       `json:"status"                  validate:"required,oneof=confirmed tentative cancelled"`
	Details      *EventOutput `json:"details,omitempty"                                                               description:"What the event says; absent for a busy slot (a private calendar or event)"`
	Calendar     types.IDV7   `json:"calendar"                validate:"required"                                     description:"The event's own calendar"`
	Invitation   bool         `json:"invitation,omitempty"                                                            description:"An event the calendar's owner is invited to, from another calendar"`
	Answer       string       `json:"answer,omitempty"                                                                description:"For an invitation: the owner's answer to this occurrence"`
}

// OccurrencesOutput is the events of a calendar in a range.
type OccurrencesOutput struct {
	List []OccurrenceOutput `json:"list" validate:"required" description:"Events and occurrences, by start"`
}

// StatsOutput are the figures of a period of the caller's calendars.
type StatsOutput struct {
	Buckets []float64 `json:"buckets" validate:"required" description:"Hours in events of each local day (week, month) or month (year), to one decimal"`
	Events  uint      `json:"events"                      description:"Occurrences in the period, all-day ones included, cancelled ones left out"`
	Hours   float64   `json:"hours"                       description:"Time taken by busy timed events in the period, overlaps counted once, to one decimal"`
}

// NextFreeOutput is the next slot when a member and the caller are free.
type NextFreeOutput struct {
	Start         *time.Time `json:"start"          description:"Start of the slot (UTC); null when none fits before searched_until"`
	End           *time.Time `json:"end"            description:"End of the slot (UTC); null when none fits before searched_until"`
	Duration      int        `json:"duration"       description:"Length of the slot searched, in minutes"                            validate:"required"`
	SearchedUntil time.Time  `json:"searched_until" description:"End of the search, 30 days after its start"                         validate:"required"`
}

// ProjectItemOutput is an item of a project calendar.
type ProjectItemOutput struct {
	Kind   string      `json:"kind"             validate:"required,oneof=milestone sprint task" description:"milestone or task (a due date), or sprint"`
	ID     *types.IDV7 `json:"id,omitempty"                                                     description:"The milestone or task"`
	Number uint64      `json:"number,omitempty"                                                 description:"The task's or sprint's number"`
	Title  string      `json:"title"                                                            description:"The milestone's or task's name"`
	Start  time.Time   `json:"start"            validate:"required"`
	End    time.Time   `json:"end"              validate:"required"                             description:"The start for a due date; midnight after the last day of a sprint"`
	AllDay bool        `json:"all_day"                                                          description:"A sprint"`
	Done   bool        `json:"done"                                                             description:"A completed milestone or task, a closed sprint"`
}

// FeedOutput is the caller's .ics feed of a calendar.
type FeedOutput struct {
	URL        *string    `json:"url,omitempty" description:"Secret URL to subscribe to, given only when the feed is made: it is not kept"`
	CreatedAt  time.Time  `json:"created_at"                                                                                               validate:"required"`
	LastUsedAt *time.Time `json:"last_used_at"  description:"Last time a calendar app fetched it (within the hour); null if never"`
}

// AppPasswordOutput is a CalDAV app password of the caller.
type AppPasswordOutput struct {
	ID         types.IDV7 `json:"id"                   validate:"required"`
	Name       string     `json:"name"                 validate:"required" description:"What it is for: the app or device"`
	CreatedAt  time.Time  `json:"created_at"           validate:"required"`
	LastUsedAt *time.Time `json:"last_used_at"                             description:"Last time an app signed in with it (within the hour); null if never"`
	Password   *string    `json:"password,omitempty"                       description:"The password, given only when it is made: it is not kept"`
	Username   *string    `json:"username,omitempty"                       description:"The user name to sign in with (the caller's email), given with the password"`
	ServerURL  *string    `json:"server_url,omitempty"                     description:"The CalDAV server address, given with the password"`
}

// AppPasswordsOutput lists the caller's CalDAV app passwords.
type AppPasswordsOutput struct {
	List []AppPasswordOutput `json:"list" validate:"required" description:"App passwords, oldest first, without the passwords"`
}

// ProjectItemsOutput is a project's calendar in a range.
type ProjectItemsOutput struct {
	List []ProjectItemOutput `json:"list" validate:"required" description:"Due dates and sprints, by start"`
}

func getCalendarOutput(c module.Calendar) CalendarOutput {
	out := CalendarOutput{
		ID: c.ID, Kind: string(c.Kind), Owner: c.Owner, Color: c.Color, Default: c.Default,
		Visibility: string(c.Visibility), MembersCanEdit: c.MembersCanEdit, NoOverlap: c.NoOverlap,
		Access: string(c.Access), CanEdit: c.CanEdit, CanManage: c.CanManage, Hidden: c.Hidden,
		PrefColor: c.PrefColor, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Subscribed: c.Subscribed,
		Description: c.Description,
	}
	if c.Name != "" {
		out.Name = new(c.Name)
	}
	return out
}

func getEventOutput(e module.Event) EventOutput {
	return EventOutput{
		ID:                e.ID,
		Calendar:          e.Calendar,
		UID:               e.UID,
		Series:            e.Parent,
		RecurrenceID:      e.RecurrenceID,
		Start:             e.Start,
		End:               e.End,
		TimeZone:          e.TimeZone,
		AllDay:            e.AllDay,
		Busy:              e.Busy,
		Private:           e.Private,
		Masked:            e.Masked,
		Status:            string(e.Status),
		Recurrence:        e.Recurrence,
		ExDates:           e.ExDates,
		Title:             e.Title,
		Description:       e.Description,
		Location:          e.Location,
		CallEnabled:       e.CallEnabled,
		Revision:          numbers.Unsigned[uint32](e.Revision),
		CreatedBy:         e.CreatedBy,
		CreatedAt:         e.CreatedAt,
		UpdatedAt:         e.UpdatedAt,
		Attendees:         slicesteroid.Map(e.Attendees, getAttendeeOutput),
		OccurrenceAnswers: slicesteroid.Map(e.OccurrenceAnswers, getOccurrenceAnswerOutput),
		ExternalAttendees: getExternalAttendeesOutput(e),
	}
}

func getAttendeeOutput(a module.Attendee) AttendeeOutput {
	return AttendeeOutput{
		User: a.User, Answer: string(a.Answer), Comment: a.Comment, AnsweredAt: a.AnsweredAt, Hidden: a.Hidden,
	}
}

func getExternalAttendeesOutput(e module.Event) []ExternalAttendeeOutput {
	joins := e.CallJoiners()
	return slicesteroid.Map(e.External, func(a module.ExternalAttendee) ExternalAttendeeOutput {
		return ExternalAttendeeOutput{
			ID: a.ID, Email: a.Email, Answer: string(a.Answer), Comment: a.Comment, AnsweredAt: a.AnsweredAt,
			CanJoinCall: a.CanJoinCall, JoinsCall: joins[a.ID],
		}
	})
}

func getOccurrenceAnswerOutput(a module.OccurrenceAnswer) OccurrenceAnswerOutput {
	return OccurrenceAnswerOutput{
		User: a.User, Occurrence: a.Occurrence, Answer: string(a.Answer), Comment: a.Comment,
		AnsweredAt: a.AnsweredAt,
	}
}

// eventOutput is an event, with the AI apps it was created and last
// changed with.
func (r *Resources) eventOutput(ctx context.Context, e module.Event) EventOutput {
	out := getEventOutput(e)
	apps := r.apps.Outputs(ctx, e.CreatedViaApp, e.UpdatedViaApp)
	out.CreatedViaApp, out.UpdatedViaApp = apps[0], apps[1]
	return out
}

// occurrenceOutput is an occurrence, its event's details with the AI apps
// it was created and last changed with.
func (r *Resources) occurrenceOutput(ctx context.Context, o module.Occurrence) OccurrenceOutput {
	out := getOccurrenceOutput(o)
	if o.Details != nil {
		out.Details = new(r.eventOutput(ctx, *o.Details))
	}
	return out
}

func getOccurrenceOutput(o module.Occurrence) OccurrenceOutput {
	out := OccurrenceOutput{
		Event: o.Event, Series: o.Series, RecurrenceID: o.RecurrenceID, Start: o.Start, End: o.End,
		AllDay: o.AllDay, Busy: o.Busy, Status: string(o.Status), Calendar: o.Calendar, Invitation: o.Invitation,
		Answer: string(o.Answer),
	}
	if o.Details != nil {
		out.Details = new(getEventOutput(*o.Details))
	}
	return out
}

func getProjectItemOutput(p module.ProjectItem) ProjectItemOutput {
	return ProjectItemOutput{
		Kind: string(
			p.Kind,
		),
		ID:     p.ID,
		Number: numbers.Unsigned[uint64](p.Number),
		Title:  p.Title,
		Start:  p.Start,
		End:    p.End,
		AllDay: p.AllDay,
		Done:   p.Done,
	}
}

// getFeedOutput writes a feed, with its URL when just made.
func getFeedOutput(f module.Feed, url string) FeedOutput {
	out := FeedOutput{CreatedAt: f.CreatedAt, LastUsedAt: f.LastUsedAt}
	if url != "" {
		out.URL = &url
	}
	return out
}

// getAppPasswordOutput writes an app password, without the password.
func getAppPasswordOutput(p module.AppPassword) AppPasswordOutput {
	return AppPasswordOutput{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt}
}
