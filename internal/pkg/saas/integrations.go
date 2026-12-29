package saas

import (
	"context"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// PutIntegration has the integration of a manifest URL in place and set up in
// the workspace managed under `externalID`, without an admin's browser; true
// when it was added (see [integrations.Instance.Put], whose errors are
// returned as they are). Sent again, it changes nothing, but sets up an
// integration that still waits for it. [workspaces.ErrNoSuchWorkspace] when
// there is no such workspace, or it is deleted.
func (i *Instance) PutIntegration(
	ctx context.Context,
	externalID, manifestURL string,
) (integrations.Integration, bool, error) {
	w, err := i.workspaces.GetByExternalID(ctx, externalID)
	if err != nil {
		return integrations.Integration{}, false, err
	}
	if w.DeletedAt() != nil {
		return integrations.Integration{}, false, workspaces.ErrNoSuchWorkspace
	}
	return i.integrations.Put(ctx, w.ID(), manifestURL)
}
