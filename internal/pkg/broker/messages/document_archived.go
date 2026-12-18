package messages

import "busypeople.tech/server/pkg/types"

// DocumentArchived represents a message sent when a document is archived
// or unarchived. `Archived` distinguishes the two transitions.
type DocumentArchived struct {
	DocumentID types.IDV7 `json:"document_id"`
	ProjectID  types.IDV7 `json:"project_id"`
	Archived   bool       `json:"archived"`
}

// NewDocumentArchived creates a new DocumentArchived message.
func NewDocumentArchived(document, project types.IDV7, archived bool) Message {
	return &DocumentArchived{DocumentID: document, ProjectID: project, Archived: archived}
}

// GetType returns the type of the message.
func (m *DocumentArchived) GetType() Type {
	return TypeDocumentArchived
}
