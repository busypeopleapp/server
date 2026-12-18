package messages

import (
	"busypeople.tech/server/pkg/types"
)

// StorageObjectCreated represents a message sent when a storage object is created.
type StorageObjectCreated struct {
	ObjectID types.IDV7 `json:"object_id"`
}

// NewStorageObjectCreated creates a new StorageObjectCreated message.
func NewStorageObjectCreated(objectID types.IDV7) Message {
	return &StorageObjectCreated{
		ObjectID: objectID,
	}
}

// GetType gets the message type.
func (m *StorageObjectCreated) GetType() Type {
	return TypeStorageObjectCreated
}
