package realtime

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/pkg/types"
)

// PostTicketInput creates a ticket to open the realtime socket.
type PostTicketInput struct {
	auth.AuthenticatedUser
}

// GetEventsInput reads the changes since a cursor.
type GetEventsInput struct {
	auth.AuthenticatedUser

	After types.IDV7     `description:"The last_event_id the client kept, from this route or the realtime.ready frame, or the id of the last frame it handled" query:"after" validate:"required"`
	Page  types.NullIDV7 `description:"next of the previous page, with the same after; without it, the first page"                                             query:"page"`
}

// PutPresenceInput sets the status the user chose.
type PutPresenceInput struct {
	auth.AuthenticatedUser

	Status string `description:"Status: online (none chosen), away or dnd (do not disturb)" json:"status" validate:"required,oneof=online away dnd"`
}

// GetPresenceInput reads the presence of members of the session workspace.
type GetPresenceInput struct {
	workspace.AuthenticatedWorkspaceUser

	Users []types.IDV7 `description:"Users to read (repeat the param, up to 100); users outside the workspace are left out" query:"user" validate:"min=1,max=100"`
}
