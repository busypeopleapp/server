package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutMember handles adding a member to a project. Idempotent.
// Authorization: project admin or workspace admin.
func (r *Resources) HandlePutMember(ctx context.Context, in MemberInput) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}

	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}

	if err := r.projects.AddMember(ctx, p.ID(), in.UserID, false, authctx.GetUserID(ctx)); err != nil {
		return nil, r.memberChangeError(ctx, err, "add project member")
	}
	return nil, nil
}

// RegisterPutMemberRoute registers PUT /{id}/members/{user_id}.
func (r *Resources) RegisterPutMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodPut, "/{id}/members/{user_id}",
		r.HandlePutMember,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member added")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a project admin nor a workspace admin")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add project member")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Add a user as a member of the project.")),
	)
}
