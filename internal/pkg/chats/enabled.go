package chats

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/pkg/types"
)

// ErrDisabled is returned when the workspace does not have chats: the
// workspace setting `chats.enabled` is off, or its plan leaves the `chats`
// feature out. Nothing is deleted.
var ErrDisabled = errors.New("chats are disabled")

// RequireEnabled checks the workspace has chats, returning ErrDisabled
// otherwise.
func (i *Instance) RequireEnabled(ctx context.Context, workspace types.IDV7) error {
	enabled, err := i.workspaceSettings.Bool(ctx, workspace, WorkspaceEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether chats are enabled: %w", err)
	}
	if !enabled {
		return ErrDisabled
	}
	return nil
}
