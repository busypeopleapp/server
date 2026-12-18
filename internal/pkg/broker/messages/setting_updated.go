package messages

// SettingUpdated represents a message sent when a setting changed.
type SettingUpdated struct {
	Key string `json:"key"`
}

// NewSettingUpdated creates a new SettingUpdated message.
func NewSettingUpdated(key string) Message {
	return &SettingUpdated{
		Key: key,
	}
}

// GetType returns the type of the SettingUpdated message.
func (m *SettingUpdated) GetType() Type {
	return TypeSettingUpdated
}
