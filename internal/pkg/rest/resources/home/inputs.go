package home

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
)

// SummaryInput reads the caller's Home counts in the session workspace.
type SummaryInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PulseInput reads the Pulse figures of the session workspace.
type PulseInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// TeamInput reads who the caller works with in the session workspace.
type TeamInput struct {
	workspace.AuthenticatedWorkspaceUser
}
