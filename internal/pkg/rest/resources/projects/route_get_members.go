package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMembers handles searching active members of a project. All
// filters are optional (combined with AND). The caller must be an
// active member of the workspace owning the project; the project does
// not have to admit them as a member — that mirrors the workspace
// visibility model where workspace members can browse all projects.
//
// `is_admin` in the response reports the PROJECT admin flag, not the
// workspace admin flag — that is the whole reason this route exists
// instead of relying on `GET /workspaces/members`.
func (r *Resources) HandleGetMembers(ctx context.Context, in GetMembersInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}

	params := module.SearchMembersParams{
		Project:   in.ID,
		Workspace: in.WorkspaceID,
		Users:     in.UserIDs,
		AdminOnly: in.Admin,
		Source:    module.MemberSource(in.Source),
		Limit:     in.Limit(),
		Offset:    in.Offset(),
	}
	if in.Text != "" {
		params.Text = &in.Text
	}
	if in.Email != "" {
		params.Email = &in.Email
	}

	res, total, err := r.projects.SearchMembers(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search project members: %w", err)
	}

	var group *module.GroupRef
	if id := p.Group(); id != nil {
		// Who gives a right is named whatever the caller sees of the group.
		refs, refErr := r.projects.GroupRefs(ctx, []types.IDV7{*id}, module.Actor{Workspace: module.Admin(true)})
		if refErr != nil {
			return route.Response{}, fmt.Errorf("failed to read the project group: %w", refErr)
		}
		if ref, ok := refs[*id]; ok {
			group = &ref
		}
	}
	list := slicesteroid.Map(res, func(m module.ProjectMember) ProjectMemberOutput {
		return NewProjectMemberOutput(m, group)
	})
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		ProjectMembersOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetMembersRoute registers GET /{id}/members.
func (r *Resources) RegisterGetMembersRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/members",
		r.HandleGetMembers,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&ProjectMembersOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Project members list"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search project members")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Search active members of a project, optionally filtered by name, email, user, or admin role",
			),
		),
		route.WithScope("tasks:read"),
	)
}
