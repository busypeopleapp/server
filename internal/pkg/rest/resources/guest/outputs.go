package guest

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

// EventOutput is an event, for someone invited to it by email. Neither
// its description nor who else is invited is told.
type EventOutput struct {
	State      string     `json:"state"                validate:"required,oneof=active changed cancelled passed read_only" description:"active, changed (the time changed since they answered: answer again), cancelled (or deleted, or the invitation withdrawn), passed, or read_only; only active and changed take an answer"`
	Title      string     `json:"title"`
	Workspace  string     `json:"workspace"            validate:"required"                                                 description:"Name of the workspace"`
	Organizer  string     `json:"organizer,omitempty"                                                                      description:"Name of the organizer"`
	Start      *time.Time `json:"start"                                                                                    description:"Start, of its first occurrence for a series; null once the event is deleted"`
	End        *time.Time `json:"end"                                                                                      description:"End, excluded; null once the event is deleted"`
	TimeZone   string     `json:"time_zone,omitempty"                                                                      description:"IANA time zone of the event"`
	AllDay     bool       `json:"all_day"`
	Recurrence string     `json:"recurrence,omitempty"                                                                     description:"RFC 5545 repeat rule of a series"`
	Location   string     `json:"location,omitempty"`
	Revision   uint32     `json:"revision"                                                                                 description:"To send back with the answer"`
	Email      string     `json:"email"                validate:"required"                                                 description:"The address invited"`
	Answer     string     `json:"answer"               validate:"required,oneof=needs_action accepted tentative declined"  description:"Their answer to all of the event"`
	Comment    string     `json:"comment,omitempty"                                                                        description:"Their note"`
	AnsweredAt *time.Time `json:"answered_at"                                                                              description:"When they answered; null if not yet"`
}

// InvitationOutput is what a link opens, before any code is given.
type InvitationOutput struct {
	Kind      string     `json:"kind"      validate:"required,oneof=page call" description:"What the link opens: page or call"`
	Workspace string     `json:"workspace" validate:"required"                 description:"Name of the workspace"`
	Inviter   string     `json:"inviter"   validate:"required"                 description:"Name of who invites"`
	Email     string     `json:"email"     validate:"required"                 description:"The address the code goes to, partly hidden"`
	Guest     types.IDV7 `json:"guest"     validate:"required"                 description:"Identifies who is invited: the same for an address in a workspace, so that a browser keeps one session for all their links"`
	Code      CodeOutput `json:"code"      validate:"required"                 description:"The codes sent by POST /guest/code"`
}

// CallOutput is the call of a link, as a guest sees it.
type CallOutput struct {
	State   string                `json:"state"    validate:"required,oneof=early waiting open" description:"early (the call of an event, before its start), waiting (nobody from the workspace is in it yet) or open (they may join)"`
	OpensAt *time.Time            `json:"opens_at"                                              description:"When an early call takes them; null otherwise, or when it is too far to tell"`
	Call    *callsrest.CallOutput `json:"call"                                                  description:"The call, without its chat, and who is in it now, with their names; null for the call of an event nobody started"`
}

// CodeOutput describes the one-time codes.
type CodeOutput struct {
	Length   int `json:"length"   validate:"required" description:"Number of digits"`
	Lifetime int `json:"lifetime" validate:"required" description:"Seconds a code works"`
}

// CodeSentOutput is a code sent.
type CodeSentOutput struct {
	ResendIn int `json:"resend_in" validate:"required" description:"Seconds before another code may be asked for"`
}

// SessionOutput is the session of a guest.
type SessionOutput struct {
	Name      *string   `json:"name"       description:"The name they gave; null until then"`
	ExpiresAt time.Time `json:"expires_at"                                                   validate:"required"`
}

// NewSessionOutput is a session just opened.
type NewSessionOutput struct {
	SessionOutput

	Token string `json:"token" validate:"required" description:"Secret token of the session, for the header X-BusyPeople-Guest-Session"`
}

// PageOutput is a page, as a guest reads it.
type PageOutput struct {
	Name    string          `json:"name"     description:"Name of the page; empty for none"`
	Version int32           `json:"version"  description:"Number of its latest saved version; 0 before anything was saved"`
	SavedAt time.Time       `json:"saved_at" description:"When this version was saved"                                                                                                                                                              validate:"required"`
	Content json.RawMessage `json:"content"  description:"ProseMirror doc JSON. Mentions and widgets keep their kind only, and page links, quoted messages and event cards no attribute, but their block id (busypeople.id). Comments are left out" validate:"required"`

	CanApprove bool            `json:"can_approve" description:"They may approve this version now, or ask for changes"`
	Approval   *ApprovalOutput `json:"approval"    description:"Their decision on this version; null without one"`
}

// ApprovalOutput is the decision of a guest on a page version.
type ApprovalOutput struct {
	Version   int32     `json:"version"    validate:"required"`
	Decision  string    `json:"decision"   validate:"required" description:"approved or changes_requested"`
	Note      *string   `json:"note"                           description:"Their note; null without one"`
	CreatedAt time.Time `json:"created_at" validate:"required"`
}

func getApprovalOutput(a documents.Approval) ApprovalOutput {
	return ApprovalOutput{Version: a.Version, Decision: string(a.Decision), Note: a.Note, CreatedAt: a.CreatedAt}
}

// PageVersionOutput is the latest saved version of a page.
type PageVersionOutput struct {
	Version int32 `json:"version" description:"Number of the latest saved version"`
}

func getSessionOutput(s guests.Session) SessionOutput {
	out := SessionOutput{ExpiresAt: s.ExpiresAt}
	if s.Name != "" {
		out.Name = &s.Name
	}
	return out
}

func getEventOutput(l calendars.LinkedEvent) EventOutput {
	out := EventOutput{
		State: string(l.State), Title: l.Title, Workspace: l.Workspace, Organizer: l.Organizer,
		Email: l.Attendee.Email, Answer: string(l.Attendee.Answer), Comment: l.Attendee.Comment,
		AnsweredAt: l.Attendee.AnsweredAt,
	}
	if e := l.Event; e != nil {
		out.Start, out.End, out.TimeZone, out.AllDay = &e.Start, &e.End, e.TimeZone, e.AllDay
		out.Recurrence, out.Location, out.Revision = e.Recurrence, e.Location, numbers.Unsigned[uint32](e.Revision)
	}
	return out
}
