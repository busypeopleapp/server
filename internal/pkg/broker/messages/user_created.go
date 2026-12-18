package messages

import "busypeople.tech/server/pkg/types"

// UserCreated represents a message sent when a user is created.
type UserCreated struct {
	UserID types.IDV7 `json:"user_id"`
}

// NewUserCreated creates a new UserCreated message.
func NewUserCreated(id types.IDV7) Message {
	return &UserCreated{
		UserID: id,
	}
}

// GetType returns the type of the message.
func (m *UserCreated) GetType() Type {
	return TypeUserCreated
}
