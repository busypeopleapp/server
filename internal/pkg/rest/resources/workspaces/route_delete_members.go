package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteMember removes a member from the session workspace.
// Idempotent. An admin cannot be removed: their admin rights must be
// revoked first, so a workspace always keeps an admin and nobody removes
// themselves. The removal is soft: see `workspaces.Instance.RemoveMember`.
func (r *Resources) HandleDeleteMember(ctx context.Context, in MemberInput) (http.Header, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	admin, err := r.ws.IsAdmin(ctx, in.WorkspaceID, in.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to check admin rights: %w", err)
	}
	if admin {
		return nil, resterrors.NewMemberIsAdmin()
	}
	if err = r.ws.RemoveMember(
		ctx,
		in.WorkspaceID,
		in.UserID,
		&in.Session.User,
	); err != nil {
		return nil, fmt.Errorf("failed to remove member: %w", err)
	}
	return nil, nil
}

// RegisterDeleteMemberRoute registers DELETE /members/{user_id}.
func (r *Resources) RegisterDeleteMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/members/{user_id}",
		r.HandleDeleteMember,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member removed")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The member is an admin: revoke their admin rights first (MemberIsAdmin), or an integration's bot, removed with its integration (ManagedByIntegration)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove workspace member")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Remove a member from the workspace: they lose access, while their account, other workspaces and content stay. Their names and project and chat memberships are kept and come back if they are added again. An admin cannot be removed: revoke their admin rights first.",
		)),
	)
}
