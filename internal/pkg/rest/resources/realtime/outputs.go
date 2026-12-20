package realtime

import (
	"time"

	module "busypeople.tech/server/internal/pkg/realtime"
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

func getPresenceOutput(p module.Presence) PresenceOutput {
	return PresenceOutput{User: p.User, Status: string(p.Status), LastSeen: p.LastSeen, Auto: p.Auto}
}
