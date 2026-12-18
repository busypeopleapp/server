package messages

import "busypeople.tech/server/pkg/types"

// SessionRenamed is published on the normal channel when a user names one
// of their sessions, so the user's sockets refresh their sessions list.
type SessionRenamed struct {
	UserID    types.IDV7 `json:"user_id"`
	SessionID types.IDV7 `json:"session_id"`
}

// NewSessionRenamed creates a SessionRenamed message.
func NewSessionRenamed(user, session types.IDV7) Message {
	return &SessionRenamed{UserID: user, SessionID: session}
}

// GetType returns the type of the message.
func (m *SessionRenamed) GetType() Type {
	return TypeSessionRenamed
}
