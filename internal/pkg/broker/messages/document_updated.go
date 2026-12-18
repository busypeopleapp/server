package messages

import "busypeople.tech/server/pkg/types"

// DocumentUpdated represents a message sent when a document is updated.
// Carries just the identity — consumers re-fetch the row when needed.
type DocumentUpdated struct {
	DocumentID  types.IDV7 `json:"document_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewDocumentUpdated creates a new DocumentUpdated message.
func NewDocumentUpdated(document, workspace types.IDV7) Message {
	return &DocumentUpdated{DocumentID: document, WorkspaceID: workspace}
}

// GetType returns the type of the message.
func (m *DocumentUpdated) GetType() Type {
	return TypeDocumentUpdated
}
