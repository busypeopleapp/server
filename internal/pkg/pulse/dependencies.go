package pulse

import (
	"context"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// WorkspaceSettings tells whether the workspace uses nicknames, for the
// names of members who joined.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}

// Documents tells which pages the viewer sees.
type Documents interface {
	PageFilter(ctx context.Context, workspace types.IDV7, viewer documents.Viewer) (documents.PageFilter, error)
}
