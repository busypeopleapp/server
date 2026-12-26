package calendars

import (
	"time"

	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// GetCalendarsInput lists the caller's calendars.
type GetCalendarsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PostCalendarInput creates a calendar.
type PostCalendarInput struct {
	workspace.AuthenticatedWorkspaceUser

	Name           string  `json:"name"                       validate:"required,max=100"               description:"Name of the calendar"`
	Color          string  `json:"color,omitempty"            validate:"omitempty,max=7"                description:"Color, #rrggbb"`
	Visibility     *string `json:"visibility,omitempty"       validate:"omitempty,oneof=public private" description:"public (members see its events) or private (members see only when it is busy); private by default for a personal calendar, public for a shared one"`
	Shared         bool    `json:"shared,omitempty"                                                     description:"A shared calendar of the workspace (workspace admins), not a personal one"`
	MembersCanEdit bool    `json:"members_can_edit,omitempty"                                           description:"Shared calendars: every member may change its events"`
	NoOverlap      bool    `json:"no_overlap,omitempty"                                                 description:"Shared calendars: refuse busy events that overlap"`
	Description    string  `json:"description,omitempty"      validate:"max=4000"                       description:"Description, up to 1000 characters (a meeting room's capacity...)"`
}

// CalendarInput names a calendar.
type CalendarInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the calendar"`
}

// PatchCalendarInput changes a calendar.
type PatchCalendarInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID             types.IDV7 `path:"id" description:"Identifier of the calendar"`
	Name           *string    `          description:"Name of the calendar; empty clears a default calendar's name" json:"name,omitempty"             validate:"omitempty,max=100"`
	Color          *string    `          description:"Color, #rrggbb; empty clears it"                              json:"color,omitempty"            validate:"omitempty,max=7"`
	Visibility     *string    `          description:"public or private"                                            json:"visibility,omitempty"       validate:"omitempty,oneof=public private"`
	MembersCanEdit *bool      `          description:"Shared calendars: every member may change its events"         json:"members_can_edit,omitempty"`
	NoOverlap      *bool      `          description:"Shared calendars: refuse busy events that overlap"            json:"no_overlap,omitempty"`
	Description    *string    `          description:"Description, up to 1000 characters; empty clears it"          json:"description,omitempty"      validate:"omitempty,max=4000"`
}

// SharedCalendarsInput lists the workspace's shared calendars.
type SharedCalendarsInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Search string `query:"search" description:"Part of the name; only the names the caller may read match" transform:"trimSpaces"`
}

// PutPrefsInput adds a calendar to the caller's list, or changes how they
// show it.
type PutPrefsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id" description:"Identifier of the calendar"`
	Hidden bool       `          description:"Hide it from the caller's view"                            json:"hidden"`
	Color  string     `          description:"The caller's color for it, #rrggbb; empty: the calendar's" json:"color,omitempty" validate:"omitempty,max=7"`
}

// MemberCalendarsInput lists a member's personal calendars.
type MemberCalendarsInput struct {
	workspace.AuthenticatedWorkspaceUser

	User types.IDV7 `path:"user" description:"Identifier of the member"`
}

// NextFreeInput looks for the next slot when a member and the caller are
// free.
type NextFreeInput struct {
	workspace.AuthenticatedWorkspaceUser

	User     types.IDV7 `path:"user" description:"Identifier of the member"`
	Duration int32      `            description:"Length of the slot in minutes, 5 to 1440, a multiple of 5; absent or 0: the workspace setting calendars.free_slot_minutes" query:"duration" validate:"min=0"`
	From     *time.Time `            description:"Start of the search (RFC 3339), rounded up to the next 15 minutes; absent: now"                                            query:"from"`
}

// GetEventsInput reads a calendar's events in a date range.
type GetEventsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID   types.IDV7 `path:"id" description:"Identifier of the calendar"`
	From *time.Time `          description:"Start of the range (RFC 3339)"                      query:"from" validate:"required"`
	To   *time.Time `          description:"End of the range, excluded, at most 366 days later" query:"to"   validate:"required"`
}

// GetProjectEventsInput reads a project's calendar in a date range.
type GetProjectEventsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Project types.IDV7 `path:"project" description:"Identifier of the project"`
	From    *time.Time `               description:"Start of the range (RFC 3339)"                      query:"from" validate:"required"`
	To      *time.Time `               description:"End of the range, excluded, at most 366 days later" query:"to"   validate:"required"`
}

// PostEventInput adds an event to a calendar.
type PostEventInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID                types.IDV7              `path:"id" description:"Identifier of the calendar"`
	Title             string                  `          description:"Title"                                                                                                                                   json:"title"                        validate:"required,max=200"`
	Description       string                  `          description:"Description"                                                                                                                             json:"description,omitempty"        validate:"max=10000"`
	Location          string                  `          description:"Place"                                                                                                                                   json:"location,omitempty"           validate:"max=500"`
	Start             *time.Time              `          description:"Start (RFC 3339); midnight UTC of its first day for an all-day event"                                                                    json:"start"                        validate:"required"`
	End               *time.Time              `          description:"End, excluded; midnight UTC of the day after its last for an all-day event"                                                              json:"end"                          validate:"required"`
	TimeZone          string                  `          description:"IANA time zone a series repeats in (UTC by default)"                                                                                     json:"time_zone,omitempty"          validate:"max=64"`
	AllDay            bool                    `          description:"An all-day event"                                                                                                                        json:"all_day,omitempty"`
	Busy              *bool                   `          description:"Makes the calendar busy; true by default, false for all-day events"                                                                      json:"busy,omitempty"`
	Private           bool                    `          description:"Shows it as a busy slot only, to anyone but who manages the calendar"                                                                    json:"private,omitempty"`
	Status            string                  `          description:"confirmed (default), tentative or cancelled"                                                                                             json:"status,omitempty"             validate:"omitempty,oneof=confirmed tentative cancelled"`
	Recurrence        string                  `          description:"RFC 5545 repeat rule (RRULE), e.g. FREQ=WEEKLY;BYDAY=MO,WE: makes it a series"                                                           json:"recurrence,omitempty"         validate:"max=1000"`
	CallEnabled       bool                    `          description:"Gives it a call, for the whole series; not for an all-day event, nor without chats in the workspace"                                     json:"call_enabled,omitempty"`
	Attendees         []types.IDV7            `          description:"Members invited; the caller is the organizer. A bot with can_join_calls, one at most, does not count among the 100, and accepts at once" json:"attendees,omitempty"          validate:"max=101"`
	ExternalAttendees []ExternalAttendeeInput `          description:"People invited by email, without an account in the workspace; with attendees, at most 100 in all"                                        json:"external_attendees,omitempty" validate:"max=100"`
}

// ExternalAttendeeInput is someone invited by email.
type ExternalAttendeeInput struct {
	Email       string `json:"email"                   description:"Email address of someone who is not a member of the workspace, ignoring case"`
	CanJoinCall *bool  `json:"can_join_call,omitempty" description:"Lets them join the event's call, at most 5 people; left out or null: unchanged, or not chosen for someone new"`
}

// EventInput names an event.
type EventInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the event"`
}

// PatchEventInput changes an event, a series or some of its occurrences.
type PatchEventInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID                types.IDV7               `path:"id" description:"Identifier of the event or series"`
	Scope             string                   `          description:"For a series: all (default), one occurrence, or it and the following ones"                                               query:"scope"      validate:"omitempty,oneof=all one following"`
	Occurrence        *time.Time               `          description:"Original start of the occurrence, for one or following"                                                                  query:"occurrence"`
	Title             *string                  `          description:"Title"                                                                                                                                      validate:"omitempty,max=200"                             json:"title,omitempty"`
	Description       *string                  `          description:"Description"                                                                                                                                validate:"omitempty,max=10000"                           json:"description,omitempty"`
	Location          *string                  `          description:"Place"                                                                                                                                      validate:"omitempty,max=500"                             json:"location,omitempty"`
	Start             *time.Time               `          description:"Start of the target: the series, or the occurrence"                                                                                                                                                  json:"start,omitempty"`
	End               *time.Time               `          description:"End, excluded"                                                                                                                                                                                       json:"end,omitempty"`
	TimeZone          *string                  `          description:"IANA time zone a series repeats in"                                                                                                         validate:"omitempty,max=64"                              json:"time_zone,omitempty"`
	AllDay            *bool                    `          description:"An all-day event"                                                                                                                                                                                    json:"all_day,omitempty"`
	Busy              *bool                    `          description:"Makes the calendar busy"                                                                                                                                                                             json:"busy,omitempty"`
	Private           *bool                    `          description:"Shows it as a busy slot only, to anyone but who manages the calendar"                                                                                                                                json:"private,omitempty"`
	Status            *string                  `          description:"confirmed, tentative or cancelled"                                                                                                          validate:"omitempty,oneof=confirmed tentative cancelled" json:"status,omitempty"`
	Recurrence        *string                  `          description:"RFC 5545 repeat rule; empty makes a series a single event"                                                                                  validate:"omitempty,max=1000"                            json:"recurrence,omitempty"`
	CallEnabled       *bool                    `          description:"Turns its call on or off, for the whole series (not with scope one); an all-day event has none: send false with all_day"                                                                             json:"call_enabled,omitempty"`
	Attendees         *[]types.IDV7            `          description:"Replaces who is invited: the organizer only, for the whole event (scope all)"                                                               validate:"omitempty,max=101"                             json:"attendees,omitempty"`
	ExternalAttendees *[]ExternalAttendeeInput `          description:"Replaces who is invited by email: the organizer only, for the whole event (scope all); absent: nothing changes"                             validate:"omitempty,max=100"                             json:"external_attendees,omitempty"`
}

// EventCallInput names the call of an event.
type EventCallInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id" description:"Identifier of the event, series or changed occurrence"`
	Occurrence *time.Time `          description:"For a series: original start of the occurrence"        query:"occurrence"`
}

// PostEventCallInput starts the call of an event.
type PostEventCallInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id" description:"Identifier of the event, series or changed occurrence"`
	Occurrence *time.Time `          description:"For a series: original start of the occurrence"        query:"occurrence"`
	Kind       string     `          description:"audio or video (default), when it starts"                                 json:"kind,omitempty" validate:"omitempty,oneof=audio video"`
	Device     string     `          description:"Identifier of the caller's device"                                        json:"device"         validate:"required,max=64"`
}

// EventCallDeviceInput is a device in the call of an event.
type EventCallDeviceInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id" description:"Identifier of the event, series or changed occurrence"`
	Occurrence *time.Time `          description:"For a series: original start of the occurrence"        query:"occurrence"`
	Device     string     `          description:"Identifier of the caller's device"                                        json:"device" validate:"required,max=64"`
}

// PostEventCallBotInput invites a bot to the call of an event.
type PostEventCallBotInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7  `path:"id" description:"Identifier of the event, series or changed occurrence"`
	Occurrence *time.Time  `          description:"For a series: original start of the occurrence"                                                                  query:"occurrence"`
	Bot        types.IDV7  `          description:"The bot, a member of the workspace whose bot.can_join_calls is true"                                                                json:"bot"               validate:"required"`
	Project    *types.IDV7 `          description:"A project the call is about, told to the bot when it sees it (project_hidden otherwise); the caller must see it"                    json:"project,omitempty"`
}

// EventCallBotInput designates a bot in the call of an event.
type EventCallBotInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"  description:"Identifier of the event, series or changed occurrence"`
	Occurrence *time.Time `           description:"For a series: original start of the occurrence"        query:"occurrence"`
	Bot        types.IDV7 `path:"bot" description:"The id of the bot in the call's bots"`
}

// PutEventCallConsentInput answers a bot of the call of an event.
type PutEventCallConsentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"  description:"Identifier of the event, series or changed occurrence"`
	Occurrence *time.Time `           description:"For a series: original start of the occurrence"        query:"occurrence"`
	Bot        types.IDV7 `path:"bot" description:"The id of the bot in the call's bots"`
	Answer     string     `           description:"accepted (the bot gets the caller's audio) or refused"                    json:"answer" validate:"required,oneof=accepted refused"`
}

// DeleteEventInput deletes an event, a series or some of its occurrences.
type DeleteEventInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id" description:"Identifier of the event or series"`
	Scope      string     `          description:"For a series: all (default), one occurrence, or it and the following ones" query:"scope"      validate:"omitempty,oneof=all one following"`
	Occurrence *time.Time `          description:"Original start of the occurrence, for one or following"                    query:"occurrence"`
}

// PutAnswerInput answers an invitation.
type PutAnswerInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id" description:"Identifier of the event, series or changed occurrence"`
	Answer     string     `          description:"accepted, tentative or declined"                                              json:"answer"               validate:"required,oneof=accepted tentative declined"`
	Comment    string     `          description:"A note for the organizer"                                                     json:"comment,omitempty"    validate:"max=500"`
	Occurrence *time.Time `          description:"Original start of the one occurrence of a series answered; absent: all of it" json:"occurrence,omitempty"`
}

// GetStatsInput reads the figures of a period of the caller's calendars.
type GetStatsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Period   string `query:"period"    validate:"required,oneof=week month year" description:"week (7 days from start), month or year (the calendar month or year starting on start)"`
	Start    string `query:"start"     validate:"required,datetime=2006-01-02"   description:"First local day of the period, YYYY-MM-DD: the 1st for a month, 1 January for a year"`
	TimeZone string `query:"time_zone" validate:"required,max=64"                description:"IANA time zone cutting the period into local days"`
}

// ProjectFeedInput is a project calendar's feed of the caller.
type ProjectFeedInput struct {
	workspace.AuthenticatedWorkspaceUser

	Project types.IDV7 `path:"project" description:"Identifier of the project"`
}

// GetFeedContentInput fetches a feed: its secret token is the only
// credential.
type GetFeedContentInput struct {
	auth.MaybeAuthenticatedUser

	Token string `path:"token" validate:"required,max=80" description:"Secret token of the feed, with or without .ics"`
}

// AppPasswordsInput lists the caller's CalDAV app passwords.
type AppPasswordsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PostAppPasswordInput makes a CalDAV app password.
type PostAppPasswordInput struct {
	workspace.AuthenticatedWorkspaceUser

	Name string `json:"name" validate:"required,max=100" description:"What it is for: the app or device" example:"iPhone"`
}

// AppPasswordInput is one of the caller's CalDAV app passwords.
type AppPasswordInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the app password"`
}

// GetInvitationsInput lists the caller's invitations in a date range.
type GetInvitationsInput struct {
	workspace.AuthenticatedWorkspaceUser

	From   *time.Time `description:"Start of the range (RFC 3339)"                                                                                                     query:"from"   validate:"required"`
	To     *time.Time `description:"End of the range, excluded, at most 366 days later"                                                                                query:"to"     validate:"required"`
	Answer string     `description:"Only the occurrences answered so, comma-separated: needs_action (not answered yet), accepted, tentative, declined; all when empty" query:"answer" validate:"max=100"  transform:"trimSpaces"`
}
