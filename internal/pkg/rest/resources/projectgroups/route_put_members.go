package projectgroups

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutMember adds a user as a member of the group. Idempotent. Only the
// group admins and the workspace admins may do it.
func (r *Resources) HandlePutMember(ctx context.Context, in MemberInput) (http.Header, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.AddGroupMember(ctx, in.ID, in.UserID, false); err != nil {
		return nil, r.groupError(ctx, err)
	}
	return nil, nil
}

// RegisterPutMemberRoute registers PUT /project-groups/{id}/members/{user_id}.
func (r *Resources) RegisterPutMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodPut, "/{id}/members/{user_id}",
		r.HandlePutMember,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member added")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a group admin nor a workspace admin")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user is not a member of this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add project group member")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Add a user as a member of the project group.")),
	)
}
