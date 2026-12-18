package messages

import "busypeople.tech/server/pkg/types"

// ProjectAddedMember represents a message sent when a user has been added on a project.
// When the user is added as an admin, a separate ProjectGrantAdmin
// message is also emitted by the same operation — consumers that care
// about role can wait for that follow-up event.
type ProjectAddedMember struct {
	ProjectID types.IDV7 `json:"project_id"`
	UserID    types.IDV7 `json:"user_id"`
	// WithWorkspace tells the user joined along with being added to the
	// workspace: the mail of that addition lists the project, so this
	// one sends none.
	WithWorkspace bool `json:"with_workspace,omitempty"`
}

// NewProjectAddedMember creates a new ProjectAddedMember message.
func NewProjectAddedMember(project, user types.IDV7) Message {
	return &ProjectAddedMember{
		ProjectID: project,
		UserID:    user,
	}
}

// GetType returns the type of the message.
func (m *ProjectAddedMember) GetType() Type {
	return TypeProjectAddedMember
}
