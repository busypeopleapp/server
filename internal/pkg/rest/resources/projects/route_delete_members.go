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

// HandleDeleteMember handles removing a member from a project. Idempotent.
// Authorization: project admin or workspace admin.
func (r *Resources) HandleDeleteMember(ctx context.Context, in MemberInput) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}

	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}

	if err := r.projects.RemoveMember(ctx, p.ID(), in.UserID, authctx.GetUserID(ctx)); err != nil {
		return nil, r.memberChangeError(ctx, err, "remove project member")
	}
	return nil, nil
}

// RegisterDeleteMemberRoute registers DELETE /{id}/members/{user_id}.
func (r *Resources) RegisterDeleteMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/{id}/members/{user_id}",
		r.HandleDeleteMember,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member removed")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a project admin nor a workspace admin")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The member belongs to the project through its group (ProjectMemberInherited)",
			),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove project member")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Remove a user from the project.")),
	)
}
