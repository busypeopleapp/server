package realtime

import (
	"encoding/json"
	"time"

	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/pkg/types"
)

// TicketOutput is a ticket to open the realtime socket.
type TicketOutput struct {
	Ticket    string    `json:"ticket"     description:"Single-use ticket, passed as the ticket query parameter of GET /realtime" validate:"required"`
	ExpiresAt time.Time `json:"expires_at" description:"When the ticket stops being valid"                                        validate:"required"`
}

// PresenceOutput is a user's presence.
type PresenceOutput struct {
	User     types.IDV7 `json:"user"                description:"User identifier"                                           validate:"required"`
	Status   string     `json:"status"              description:"online, away, dnd (do not disturb) or offline"             validate:"required,oneof=online away dnd offline"`
	LastSeen *time.Time `json:"last_seen,omitempty" description:"Last time the user was seen connected"`
	Auto     bool       `json:"auto,omitempty"      description:"Away because the user is idle on every device, not chosen"`
}

// PresencesOutput lists presences.
type PresencesOutput struct {
	List []PresenceOutput `json:"list" description:"Presence of each requested member" validate:"required"`
}

// EventOutput is a live change, as its realtime frame.
type EventOutput struct {
	ID        types.IDV7      `json:"id"                  description:"Identifier of the change, which its realtime frame carries"                            validate:"required"`
	Type      string          `json:"type"                description:"Type of the frame, such as project.event"                                              validate:"required"`
	Workspace *types.IDV7     `json:"workspace,omitempty" description:"Workspace of the change; none for the caller's own changes (preferences, sessions...)"`
	Data      json.RawMessage `json:"data,omitempty"      description:"The change, as its realtime frame carries it"`
}

// EventsOutput is a page of the changes since a cursor.
type EventsOutput struct {
	List        []EventOutput `json:"list"                    description:"The changes, oldest first; those of the minute before the cursor come again" validate:"required"`
	Next        *types.IDV7   `json:"next,omitempty"          description:"Pass it as page to get the next page; none on the last one"`
	LastEventID *types.IDV7   `json:"last_event_id,omitempty" description:"The cursor to keep for next time, on the last page only"`
}

func getEventsOutput(p changes.Page) EventsOutput {
	out := EventsOutput{List: make([]EventOutput, 0, len(p.Changes)), Next: p.Next, LastEventID: p.LastEventID}
	for _, f := range p.Changes {
		out.List = append(out.List, EventOutput{ID: *f.ID, Type: f.Type, Workspace: f.Workspace, Data: f.Data})
	}
	return out
}

func getPresenceOutput(p module.Presence) PresenceOutput {
	return PresenceOutput{User: p.User, Status: string(p.Status), LastSeen: p.LastSeen, Auto: p.Auto}
}
