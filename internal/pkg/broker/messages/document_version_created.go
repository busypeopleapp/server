package messages

import "busypeople.tech/server/pkg/types"

// DocumentVersionCreated represents a message sent when a new version
// of a document is created. `Version` is the integer version number
// that was assigned.
type DocumentVersionCreated struct {
	VersionID   types.IDV7 `json:"version_id"`
	DocumentID  types.IDV7 `json:"document_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
	Version     int32      `json:"version"`
	// ActorID is who saved it, when known.
	ActorID types.NullIDV7 `json:"actor_id,omitzero"`
}

// NewDocumentVersionCreated creates a new DocumentVersionCreated message.
func NewDocumentVersionCreated(
	versionID, document, workspace types.IDV7,
	version int32,
	actor *types.IDV7,
) Message {
	return &DocumentVersionCreated{
		VersionID:   versionID,
		DocumentID:  document,
		WorkspaceID: workspace,
		Version:     version,
		ActorID:     types.NewNullIDV7FromIDV7(actor),
	}
}

// GetType returns the type of the message.
func (m *DocumentVersionCreated) GetType() Type {
	return TypeDocumentVersionCreated
}
