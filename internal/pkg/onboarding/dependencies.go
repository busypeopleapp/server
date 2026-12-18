package onboarding

import (
	"context"

	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// WorkspaceSettings reads whether the workspace has calendars, for the
// calendar_app step.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}
