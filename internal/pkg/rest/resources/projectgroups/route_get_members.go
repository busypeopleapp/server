package projectgroups

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMembers searches the members of a project group, with the shape
// of the project members; `is_admin` is the group admin flag. Whoever sees
// the group may search them.
func (r *Resources) HandleGetMembers(ctx context.Context, in GetMembersInput) (route.Response, error) {
	if _, restErr := r.loadGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	params := module.SearchGroupMembersParams{
		Group:     in.ID,
		Workspace: in.WorkspaceID,
		Users:     in.UserIDs,
		AdminOnly: in.Admin,
		Limit:     in.Limit(),
		Offset:    in.Offset(),
	}
	if in.Text != "" {
		params.Text = &in.Text
	}
	if in.Email != "" {
		params.Email = &in.Email
	}
	res, total, err := r.projects.SearchGroupMembers(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search project group members: %w", err)
	}
	list := slicesteroid.Map(res, NewGroupMemberOutput)
	resp, restErr := route.MakePaginatedResponse(
		ctx, GroupMembersOutput{List: list}, int64(len(list)), in.Offset(), total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetMembersRoute registers GET /project-groups/{id}/members.
func (r *Resources) RegisterGetMembersRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/{id}/members",
		r.HandleGetMembers,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&GroupMembersOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Project group members list"),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search project group members")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Search the members of a project group, optionally filtered by name, email, user, or admin role")),
		route.WithScope("tasks:read"),
	)
}
