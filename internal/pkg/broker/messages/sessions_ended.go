package messages

import "busypeople.tech/server/pkg/types"

// SessionsEnded is published on the normal channel when sessions of a user
// end: their realtime sockets close with the reason, on every instance, and
// the user's other sockets refresh their sessions list.
type SessionsEnded struct {
	UserID     types.IDV7   `json:"user_id"`
	SessionIDs []types.IDV7 `json:"session_ids"`
	// Reason is an auth.EndReason.
	Reason string `json:"reason"`
}

// NewSessionsEnded creates a SessionsEnded message.
func NewSessionsEnded(user types.IDV7, sessions []types.IDV7, reason string) Message {
	return &SessionsEnded{UserID: user, SessionIDs: sessions, Reason: reason}
}

// GetType returns the type of the message.
func (m *SessionsEnded) GetType() Type {
	return TypeSessionsEnded
}
