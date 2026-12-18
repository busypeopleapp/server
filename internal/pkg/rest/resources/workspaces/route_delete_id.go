package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteID lets an instance admin delete a workspace: it is hidden
// from its members at once and purged once the instance's purge delay
// passed. Deleting a workspace already deleted changes nothing.
func (r *Resources) HandleDeleteID(ctx context.Context, in AdminWorkspaceInput) (http.Header, error) {
	if err := r.refuseManaged(ctx, in.ID); err != nil {
		return nil, err
	}
	err := r.ws.Delete(ctx, in.ID, &in.AuthenticatedInstanceAdmin.Session.User)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return nil, resterrors.NewNotFound(locale.Get(ctx).Get("no such workspace"))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to delete workspace: %w", err)
	}
	return nil, nil
}

// RegisterDeleteIDRoute registers DELETE /workspaces/{id}.
func (r *Resources) RegisterDeleteIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/{id}",
		r.HandleDeleteID,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace deleted")),
		route.WithResponse(http.StatusForbidden, resterrors.NewSaaSManaged(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The SaaS manages the workspace")),
		route.WithResponse(http.StatusNotFound, resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Instance admins delete a workspace. Its members lose it at once: it is not found any more, and their live connections close. It is kept, and can be restored, for the instance's purge delay (the workspaces.purge_days setting, 30 days by default), then deleted for good with all its data and files. Deleting a workspace already deleted changes nothing. A workspace the SaaS manages cannot be deleted here.",
		)),
	)
}

// refuseManaged refuses to change a workspace the SaaS manages, deleted or
// not (403 SaaSManaged); 404 when there is no such workspace.
func (r *Resources) refuseManaged(ctx context.Context, id types.IDV7) error {
	managed, err := r.ws.IsManaged(ctx, id)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return resterrors.NewNotFound(locale.Get(ctx).Get("no such workspace"))
	}
	if err != nil {
		return fmt.Errorf("failed to check whether the SaaS manages the workspace: %w", err)
	}
	if managed {
		return resterrors.NewSaaSManaged()
	}
	return nil
}
