package callbots

import (
	"time"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ListOutput is the calls of a bot.
type ListOutput struct {
	List []CallOutput `json:"list" validate:"required" description:"The calls the bot is invited to or in now"`
}

// AccessOutput is what a bot needs to take part in a call.
type AccessOutput struct {
	Call       CallOutput                  `json:"call"                  validate:"required" description:"The call, as the bot reads it"`
	SFU        *callsrest.SFUOutput        `json:"sfu"                   validate:"required" description:"The media server and the bot's token: it receives audio, and sends nothing"`
	ICEServers []callsrest.ICEServerOutput `json:"ice_servers,omitempty"                     description:"STUN and TURN servers; absent until configured"`
}

// CallOutput is a call, as a bot invited to it or in it reads it. The event
// call.invited has the same fields.
type CallOutput struct {
	ID           types.IDV7                      `json:"id"                   validate:"required"                                      description:"The bot's presence in the call: another when it is removed, then invited again"`
	Call         types.IDV7                      `json:"call"                 validate:"required"                                      description:"The call"`
	StartedAt    time.Time                       `json:"started_at"           validate:"required"                                      description:"When the call started"`
	State        string                          `json:"state"                validate:"required,oneof=invited listening disconnected" description:"invited (it has not joined yet), listening (it is connected) or disconnected (it may come back)"`
	InvitedBy    *callsrest.CallBotInviterOutput `json:"invited_by,omitempty"                                                          description:"Who invited the bot; absent when they no longer exist"`
	InvitedAt    time.Time                       `json:"invited_at"           validate:"required"`
	ExpiresAt    *time.Time                      `json:"expires_at,omitempty"                                                          description:"Until when it may join, while it is invited"`
	JoinedAt     *time.Time                      `json:"joined_at,omitempty"                                                           description:"When it joined for the first time"`
	Kind         string                          `json:"kind"                 validate:"required,oneof=channel topic event"            description:"channel (chat is set), topic (chat and task are) or event (event is)"`
	Chat         *ChatOutput                     `json:"chat,omitempty"                                                                description:"The channel or the topic of the call"`
	Task         *TaskOutput                     `json:"task,omitempty"                                                                description:"The task of the topic, whatever else the bot may read"`
	Event        *EventOutput                    `json:"event,omitempty"                                                               description:"The calendar event of the call"`
	Project      *ProjectOutput                  `json:"project,omitempty"                                                             description:"The project of the task, else the one named in the invitation"`
	Participants []PersonOutput                  `json:"participants"         validate:"required"                                      description:"The people who take part in the call, or did"`
}

// ChatOutput is the chat of a call.
type ChatOutput struct {
	ID          types.IDV7 `json:"id"                    validate:"required"`
	Name        string     `json:"name"                  validate:"required"`
	Description string     `json:"description,omitempty"`
}

// TaskOutput is the task of a topic.
type TaskOutput struct {
	ID          types.IDV7      `json:"id"                     validate:"required"`
	Number      int64           `json:"number"                 validate:"required"`
	Name        string          `json:"name"                   validate:"required"`
	Description string          `json:"description,omitempty"                      description:"In Markdown; left out of call.invited"`
	Status      string          `json:"status,omitempty"                           description:"Name of its status"`
	Assignee    *AttendeeOutput `json:"assignee,omitempty"`
	DueDate     *time.Time      `json:"due_date,omitempty"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	URL         string          `json:"url"                    validate:"required" description:"Its address, for people"`
}

// ProjectOutput is a project.
type ProjectOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// EventOutput is the calendar event of a call, or the occurrence of a series.
type EventOutput struct {
	ID          types.IDV7       `json:"id"                    validate:"required" description:"The event or series"`
	Occurrence  *time.Time       `json:"occurrence,omitempty"                      description:"For a series: original start of the occurrence"`
	Title       string           `json:"title"                 validate:"required"`
	Description string           `json:"description,omitempty"`
	Location    string           `json:"location,omitempty"`
	Start       time.Time        `json:"start"                 validate:"required"`
	End         time.Time        `json:"end"                   validate:"required"`
	Attendees   []AttendeeOutput `json:"attendees"             validate:"required" description:"The members invited, bots left out"`
}

// AttendeeOutput is a member, by name.
type AttendeeOutput struct {
	User types.IDV7 `json:"user" validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// PersonOutput is someone who takes part in a call, or did.
type PersonOutput struct {
	User     types.IDV7 `json:"user"     validate:"required"                         description:"The person: a member, or a guest when external"`
	Name     string     `json:"name"     validate:"required"`
	External bool       `json:"external"                                             description:"A guest, from outside the workspace"`
	Present  bool       `json:"present"                                              description:"They are in the call now"`
	Answer   *string    `json:"answer"   validate:"omitempty,oneof=accepted refused" description:"Whether they let the bot get their audio; null before they answer, and it does not get it then"`
}

func newCallOutput(c chats.BotCall) CallOutput {
	out := CallOutput{
		ID: c.ID, Call: c.Call, StartedAt: c.StartedAt, State: string(c.State), InvitedAt: c.InvitedAt,
		ExpiresAt: c.ExpiresAt, JoinedAt: c.JoinedAt, Kind: string(c.Kind),
		Participants: slicesteroid.Map(c.Participants, newPersonOutput),
	}
	if c.InvitedBy != nil {
		out.InvitedBy = &callsrest.CallBotInviterOutput{User: c.InvitedBy.User, Name: c.InvitedBy.Name}
	}
	if c.Chat != nil {
		out.Chat = &ChatOutput{ID: c.Chat.ID, Name: c.Chat.Name, Description: c.Chat.Description}
	}
	if t := c.Task; t != nil {
		out.Task = &TaskOutput{
			ID: t.ID, Number: t.Number, Name: t.Name, Description: t.Description, Status: t.Status,
			DueDate: t.DueDate, CompletedAt: t.CompletedAt, URL: t.URL,
		}
		if t.Assignee != nil {
			out.Task.Assignee = new(newAttendeeOutput(*t.Assignee))
		}
	}
	if e := c.Event; e != nil {
		out.Event = &EventOutput{
			ID: e.ID, Occurrence: e.Occurrence, Title: e.Title, Description: e.Description, Location: e.Location,
			Start: e.Start, End: e.End, Attendees: slicesteroid.Map(e.Attendees, newAttendeeOutput),
		}
	}
	if c.Project != nil {
		out.Project = &ProjectOutput{ID: c.Project.ID, Name: c.Project.Name}
	}
	return out
}

func newAttendeeOutput(a chats.BotCallAttendee) AttendeeOutput {
	return AttendeeOutput{User: a.User, Name: a.Name}
}

func newPersonOutput(p chats.BotCallPerson) PersonOutput {
	out := PersonOutput{User: p.User, Name: p.Name, External: p.External, Present: p.Present}
	if p.Answer != nil {
		out.Answer = new(string(*p.Answer))
	}
	return out
}
