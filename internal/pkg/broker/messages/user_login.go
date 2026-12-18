package messages

import (
	"busypeople.tech/server/pkg/types"
)

// UserLogin represents a message sent when a user logs in.
type UserLogin struct {
	UserID types.IDV7 `json:"user_id"`
}

// NewUserLogin creates a new UserLogin message with the given user identifier.
func NewUserLogin(userID types.IDV7) Message {
	return &UserLogin{
		UserID: userID,
	}
}

// GetType is the type of the UserLogin message.
func (m *UserLogin) GetType() Type {
	return TypeUserLogin
}
