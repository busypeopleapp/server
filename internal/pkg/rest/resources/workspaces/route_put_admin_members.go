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
	module "busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutAdminMember handles an instance admin adding a member to a
// workspace, by user id. Both names are mandatory. Idempotent: for an
// active member, the names are updated. A removed member is brought back.
func (r *Resources) HandlePutAdminMember(ctx context.Context, in AdminMemberInput) (http.Header, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	loc := locale.Get(ctx)
	names := module.MemberNames{FirstName: &in.FirstName, LastName: &in.LastName}
	err := r.ws.AddMember(ctx, module.AddMemberParams{
		Workspace: in.WorkspaceID,
		User:      in.UserID,
		Names:     names,
		Actor:     &in.Session.User,
	})
	if errors.Is(err, module.ErrAlreadyMember) {
		err = r.ws.UpdateMember(ctx, in.WorkspaceID, in.UserID, module.MemberUpdate{Names: names})
	}
	var nameErr *module.MemberNameError
	switch {
	case errors.As(err, &nameErr):
		return nil, memberNameError(loc, nameErr)
	case errors.Is(err, module.ErrQuota):
		return nil, resterrors.NewPlanQuota()
	case errors.Is(err, module.ErrEmailDomainNotAllowed):
		return nil, emailDomainError(loc)
	case err != nil:
		return nil, fmt.Errorf("failed to add member: %w", err)
	}
	return nil, nil
}

// RegisterPutAdminMemberRoute registers PUT /admin/{id}/members/{user_id}.
func (r *Resources) RegisterPutAdminMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodPut, "/admin/{id}/members/{user_id}",
		r.HandlePutAdminMember,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member added")),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"first_name and last_name are required, or the person's email address is outside the workspace's allowed email domains",
			),
		),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace user quota reached")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add workspace member (instance admin)")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Instance admin: add a user as a member of any workspace. Requires first_name and last_name in the body.")),
	)
}
