package messages

import (
	"time"

	"busypeople.tech/server/pkg/types"
)

// CallGuestRemoved is published on the chat channel, routed by workspace,
// when someone from outside the workspace loses access to a call, or leaves
// it: the SFU closes their sessions, and refuses the room tokens they were
// given before.
type CallGuestRemoved struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	CallID      types.IDV7 `json:"call_id"`
	GuestID     types.IDV7 `json:"guest_id"`
	// Device is the one that left; empty when they lost access, on all.
	Device string `json:"device,omitempty"`
	// LeftAt is when it did, a Unix time in milliseconds: it may be back
	// since, with a newer token.
	LeftAt int64 `json:"left_at,omitempty"`
}

// NewCallGuestRemoved creates a CallGuestRemoved message for a guest who
// lost access to a call.
func NewCallGuestRemoved(workspace, call, guest types.IDV7) Message {
	return &CallGuestRemoved{WorkspaceID: workspace, CallID: call, GuestID: guest}
}

// NewCallGuestLeft creates a CallGuestRemoved message for a device of a
// guest that left a call.
func NewCallGuestLeft(workspace, call, guest types.IDV7, device string, at time.Time) Message {
	return &CallGuestRemoved{
		WorkspaceID: workspace, CallID: call, GuestID: guest, Device: device, LeftAt: at.UnixMilli(),
	}
}

// GetType returns the type of the message.
func (m *CallGuestRemoved) GetType() Type {
	return TypeCallGuestRemoved
}
