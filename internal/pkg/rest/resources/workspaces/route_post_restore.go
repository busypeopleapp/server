package workspaces

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostRestore lets an instance admin bring back a deleted workspace,
// as it was, before its purge. Restoring a workspace in use changes
// nothing.
func (r *Resources) HandlePostRestore(ctx context.Context, in AdminWorkspaceInput) (route.Response, error) {
	if err := r.refuseManaged(ctx, in.ID); err != nil {
		return route.Response{}, err
	}
	ws, err := r.ws.Restore(ctx, in.ID, &in.AuthenticatedInstanceAdmin.Session.User)
	if errors.Is(err, workspaces.ErrRestoreTooLate) {
		return route.Response{}, resterrors.NewConflict(
			locale.Get(ctx).Get("the workspace was deleted too long ago to be restored"),
		)
	}
	return r.getWSResponse(ctx, ws, err)
}

// RegisterPostRestoreRoute registers POST /workspaces/{id}/restore.
func (r *Resources) RegisterPostRestoreRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/{id}/restore",
		r.HandlePostRestore,
		route.WithResponse(http.StatusOK, &WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Restored workspace")),
		route.WithResponse(http.StatusForbidden, resterrors.NewSaaSManaged(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The SaaS manages the workspace")),
		route.WithResponse(http.StatusNotFound, resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or already purged")),
		route.WithResponse(http.StatusConflict, resterrors.NewConflict(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Deleted longer ago than the purge delay")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Restore a deleted workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Instance admins bring back a deleted workspace as it was, with its members, data and files, as long as it was deleted less than the instance's purge delay ago. Restoring a workspace in use changes nothing. A workspace the SaaS manages cannot be restored here.",
		)),
	)
}
