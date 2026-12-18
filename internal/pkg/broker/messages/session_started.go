package messages

import "busypeople.tech/server/pkg/types"

// SessionStarted is published on the normal channel when a session is
// opened, so the user's other sockets refresh their sessions list.
type SessionStarted struct {
	UserID    types.IDV7 `json:"user_id"`
	SessionID types.IDV7 `json:"session_id"`
}

// NewSessionStarted creates a SessionStarted message.
func NewSessionStarted(user, session types.IDV7) Message {
	return &SessionStarted{UserID: user, SessionID: session}
}

// GetType returns the type of the message.
func (m *SessionStarted) GetType() Type {
	return TypeSessionStarted
}
