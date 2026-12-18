package projects

import (
	"context"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutAdmin handles promoting a project member to admin. Idempotent.
// Authorization: project admin or workspace admin. The target user must
// already be a project member.
func (r *Resources) HandlePutAdmin(ctx context.Context, in MemberInput) (http.Header, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}

	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}

	member, err := p.IsMember(ctx, in.UserID)
	if err != nil {
		r.logger.Warn("failed to check project membership", zap.Error(err))
		return nil, resterrors.NewServer()
	}
	if !member {
		return nil, resterrors.NewInvalidRequest(loc.Get("user is not a member of this project"))
	}

	if err = r.projects.SetAdmin(ctx, p.ID(), in.UserID, authctx.GetUserID(ctx)); err != nil {
		return nil, r.memberChangeError(ctx, err, "grant project admin")
	}
	return nil, nil
}

// RegisterPutAdminRoute registers PUT /{id}/admins/{user_id}.
func (r *Resources) RegisterPutAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodPut, "/{id}/admins/{user_id}",
		r.HandlePutAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin granted")),
		route.WithResponse(http.StatusBadRequest, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User is not a member of the project")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a project admin nor a workspace admin")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Grant project admin")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Promote a project member to admin. The user must already be a member.")),
	)
}
