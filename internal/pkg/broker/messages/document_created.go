package messages

import "busypeople.tech/server/pkg/types"

// DocumentCreated represents a message sent when a document is created.
type DocumentCreated struct {
	DocumentID  types.IDV7 `json:"document_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewDocumentCreated creates a new DocumentCreated message.
func NewDocumentCreated(document, workspace types.IDV7) Message {
	return &DocumentCreated{DocumentID: document, WorkspaceID: workspace}
}

// GetType returns the type of the message.
func (m *DocumentCreated) GetType() Type {
	return TypeDocumentCreated
}
