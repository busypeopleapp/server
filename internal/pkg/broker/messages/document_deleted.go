package messages

import "busypeople.tech/server/pkg/types"

// DocumentDeleted represents a message sent when a document is deleted.
type DocumentDeleted struct {
	DocumentID  types.IDV7 `json:"document_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewDocumentDeleted creates a new DocumentDeleted message.
func NewDocumentDeleted(document, workspace types.IDV7) Message {
	return &DocumentDeleted{DocumentID: document, WorkspaceID: workspace}
}

// GetType returns the type of the message.
func (m *DocumentDeleted) GetType() Type {
	return TypeDocumentDeleted
}
