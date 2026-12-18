package messages

import (
	"busypeople.tech/server/pkg/types"
)

// UserLogout represents a message sent when a user logs out.
type UserLogout struct {
	UserID types.IDV7 `json:"user_id"`
}

// NewUserLogout creates a new UserLogout message with the given user identifier.
func NewUserLogout(userID types.IDV7) Message {
	return &UserLogout{
		UserID: userID,
	}
}

// GetType is the type of the UserLogin message.
func (m *UserLogout) GetType() Type {
	return TypeUserLogout
}
