package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteMemberData handles a member erasing their own data from the
// session workspace, once they typed its slug to confirm. Their membership
// closes at once; the rest is erased in the background.
func (r *Resources) HandleDeleteMemberData(ctx context.Context, in MemberDataInput) (http.Header, error) {
	if in.Confirm != in.Workspace.Slug() {
		return nil, resterrors.NewInvalidRequest(
			locale.Get(ctx).Get("type the workspace's slug to confirm the erasure of your data"))
	}
	return nil, r.requestErasure(ctx, erasures.RequestParams{
		Workspace: in.WorkspaceID, User: in.Session.User, RequestedBy: in.Session.User,
	})
}

// HandleDeleteAdminMemberData handles an instance admin erasing a
// member's data from a workspace.
func (r *Resources) HandleDeleteAdminMemberData(ctx context.Context, in AdminMemberDataInput) (http.Header, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	return nil, r.requestErasure(ctx, erasures.RequestParams{
		Workspace: in.WorkspaceID, User: in.UserID, RequestedBy: in.AuthenticatedInstanceAdmin.Session.User,
	})
}

// RegisterDeleteMemberDataRoutes registers DELETE /members/me/data and
// DELETE /admin/{id}/members/{user_id}/data.
func (r *Resources) RegisterDeleteMemberDataRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/members/me/data",
		r.HandleDeleteMemberData,
		route.WithDecodeBody(),
		route.WithAllowedInLocked(),
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Erasure under way: the membership is closed, the rest follows within minutes",
			),
		),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The member is the workspace's last admin: name another admin first")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The confirmation is not the workspace's slug")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Erase my data from the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Erase the caller's data from the workspace (GDPR erasure), confirmed by typing its slug. They leave it for good, at once; then their messages and comments become tombstones, what only they could see is deleted, and their shared work (pages, tasks, events, groups) stays, without their name. Their account and other workspaces stay. Allowed in read-only and locked workspaces. The last admin of a workspace with other members must name another admin first. Sockets of the workspace get a workspace.member_erased frame once done.",
		)),
	)
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/admin/{id}/members/{user_id}/data",
		r.HandleDeleteAdminMemberData,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Erasure under way: the membership is closed, the rest follows within minutes",
			),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or the user is not one of its members")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The member is the workspace's last admin: name another admin first, or an integration's bot (ManagedByIntegration)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Erase a member's data (instance admin)")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Instance admin: erase a member's data from a workspace (GDPR erasure), as the member could themself, on their written request. Written to the admin log.",
		)),
	)
}

// requestErasure requests an erasure, mapping its errors.
func (r *Resources) requestErasure(ctx context.Context, params erasures.RequestParams) error {
	err := r.erasures.Request(ctx, params)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, erasures.ErrLastAdmin):
		return resterrors.NewLastAdmin()
	case errors.Is(err, erasures.ErrNotMember), errors.Is(err, module.ErrNoSuchWorkspace):
		return resterrors.NewNotFound()
	default:
		return fmt.Errorf("failed to request an erasure: %w", err)
	}
}
