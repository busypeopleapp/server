package messages

import "busypeople.tech/server/pkg/types"

// UserUpdated represents a message sent when a user is updated, with
// their preferences after the update.
type UserUpdated struct {
	UserID types.IDV7 `json:"user_id"`
	// TimeZone is the user's IANA time zone; nil means the device's.
	TimeZone *string `json:"time_zone"`
	// Locale is the user's locale code, empty when they have none.
	Locale string `json:"locale,omitempty"`
}

// NewUserUpdated creates a new UserUpdated message.
func NewUserUpdated(id types.IDV7, timeZone *string, locale string) Message {
	return &UserUpdated{
		UserID:   id,
		TimeZone: timeZone,
		Locale:   locale,
	}
}

// GetType returns the type of the message.
func (m *UserUpdated) GetType() Type {
	return TypeUserUpdated
}
