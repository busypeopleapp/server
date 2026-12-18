package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetGroups lists the groups of the session workspace, by name.
func (r *Resources) HandleGetGroups(ctx context.Context, in GetGroupsInput) (route.Response, error) {
	params := groups.ListParams{Workspace: in.WorkspaceID, Limit: in.Limit(), Offset: in.Offset()}
	if in.Text != "" {
		params.Text = &in.Text
	}
	list, total, err := r.groups.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list groups: %w", err)
	}
	out := slicesteroid.Map(list, getGroupOutput)
	return paginated(ctx, GroupsOutput{List: out}, len(out), in.Offset(), total)
}

// HandleGetGroup returns a group of the session workspace.
func (r *Resources) HandleGetGroup(ctx context.Context, in GroupInput) (route.Response, error) {
	g, err := r.groups.Get(ctx, in.WorkspaceID, in.GroupID)
	if err != nil {
		return route.Response{}, groupError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getGroupOutput(g)}, nil
}

// HandleGetGroupMembers lists the members of a group who are active
// members of the workspace, oldest first.
func (r *Resources) HandleGetGroupMembers(ctx context.Context, in GroupMembersInput) (route.Response, error) {
	list, total, err := r.groups.Members(ctx, in.WorkspaceID, in.GroupID, in.Limit(), in.Offset())
	if err != nil {
		return route.Response{}, groupError(ctx, err)
	}
	members, err := r.ws.GetMembers(ctx, in.WorkspaceID, slicesteroid.Map(list, func(m groups.Member) types.IDV7 {
		return m.User
	}))
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read group members: %w", err)
	}
	byID := make(map[types.IDV7]GroupMemberOutput, len(members))
	for _, m := range members {
		byID[m.UserID] = GroupMemberOutput{WorkspaceMemberOutput: NewWorkspaceMemberOutput(m)}
	}
	out := make([]GroupMemberOutput, 0, len(list))
	for _, m := range list {
		if o, ok := byID[m.User]; ok {
			o.AddedOn = m.AddedOn
			out = append(out, o)
		}
	}
	return paginated(ctx, GroupMembersOutput{List: out}, len(out), in.Offset(), total)
}

// HandlePostGroup creates a group, with its first members.
func (r *Resources) HandlePostGroup(ctx context.Context, in PostGroupInput) (route.Response, error) {
	g, err := r.groups.Create(ctx, groups.CreateParams{
		Workspace:   in.WorkspaceID,
		Name:        in.Name,
		Description: in.Description,
		Members:     in.Members,
		Actor:       &in.Session.User,
	})
	if err != nil {
		return route.Response{}, groupError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getGroupOutput(g)}, nil
}

// HandlePatchGroup changes the name or description of a group.
func (r *Resources) HandlePatchGroup(ctx context.Context, in PatchGroupInput) (route.Response, error) {
	g, err := r.groups.Update(ctx, in.WorkspaceID, in.GroupID, groups.UpdateParams{
		Name:        in.Name,
		Description: in.Description,
		Actor:       &in.Session.User,
	})
	if err != nil {
		return route.Response{}, groupError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getGroupOutput(g)}, nil
}

// HandleDeleteGroup deletes a group: the access it gave is no longer given.
func (r *Resources) HandleDeleteGroup(ctx context.Context, in AdminGroupInput) (http.Header, error) {
	if err := r.groups.Delete(ctx, in.WorkspaceID, in.GroupID, &in.Session.User); err != nil {
		return nil, groupError(ctx, err)
	}
	return nil, nil
}

// HandlePostGroupMembers adds active members of the workspace to a group.
func (r *Resources) HandlePostGroupMembers(ctx context.Context, in PostGroupMembersInput) (route.Response, error) {
	if err := r.groups.AddMembers(ctx, in.WorkspaceID, in.GroupID, in.Users, &in.Session.User); err != nil {
		return route.Response{}, groupError(ctx, err)
	}
	g, err := r.groups.Get(ctx, in.WorkspaceID, in.GroupID)
	if err != nil {
		return route.Response{}, groupError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getGroupOutput(g)}, nil
}

// HandleDeleteGroupMember removes a member from a group. Idempotent.
func (r *Resources) HandleDeleteGroupMember(ctx context.Context, in GroupMemberInput) (http.Header, error) {
	if err := r.groups.RemoveMember(ctx, in.WorkspaceID, in.GroupID, in.UserID, &in.Session.User); err != nil {
		return nil, groupError(ctx, err)
	}
	return nil, nil
}

// RegisterGroupRoutes registers the /groups routes.
func (r *Resources) RegisterGroupRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	notFound := route.WithResponse(http.StatusNotFound, &resterrors.Error{},
		loc.GetD(route.SPECS_DOC_DOMAIN, "No such group in the workspace"))
	rest.AddRoute(s, ResourceID, http.MethodGet, "/groups", r.HandleGetGroups,
		route.WithPagination(),
		route.WithPaginatedResponse(&GroupsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Groups of the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List groups")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"List the groups of the session workspace by name, with how many active members each has. Any member can read them, to grant access or mention them.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/groups", r.HandlePostGroup,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &GroupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Created group")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Another group has this name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Workspace admins create a group, with its first members (active members of the workspace).")),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/groups/{group_id}", r.HandleGetGroup,
		route.WithResponse(http.StatusOK, &GroupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The group")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get group")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/groups/{group_id}", r.HandlePatchGroup,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &GroupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Updated group")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Workspace admins rename a group or change its description; an empty description clears it.")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/groups/{group_id}", r.HandleDeleteGroup,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Group deleted")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Workspace admins delete a group: the access it gave is no longer given.")),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/groups/{group_id}/members", r.HandleGetGroupMembers,
		route.WithPagination(),
		route.WithPaginatedResponse(&GroupMembersOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Members of the group")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List group members")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"List the members of a group who are active members of the workspace, oldest first.")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/groups/{group_id}/members", r.HandlePostGroupMembers,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &GroupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The group")),
		notFound,
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Some users are not active members of the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add group members")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Workspace admins add active members of the workspace to a group; those already in it are skipped.")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/groups/{group_id}/members/{user_id}",
		r.HandleDeleteGroupMember,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Member removed")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove group member")),
	)
}

// paginated builds a paginated response, keeping a nil REST error nil.
func paginated(ctx context.Context, out any, count int, offset int32, total int64) (route.Response, error) {
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(count), offset, total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// groupError maps the errors of groups to REST errors.
func groupError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, groups.ErrNoSuchGroup):
		return resterrors.NewNotFound(loc.Get("no such group"))
	case errors.Is(err, groups.ErrUsedName):
		restErr := resterrors.NewConflict(loc.Get("another group has this name"))
		restErr.FieldError("name", loc.Get("another group has this name"))
		return restErr
	case errors.Is(err, groups.ErrInvalidName):
		return resterrors.NewInvalidRequest(loc.Get("invalid group name or description"))
	case errors.Is(err, groups.ErrInvalidMembers):
		return resterrors.NewInvalidRequest(loc.Get("some users are not active members of the workspace"))
	default:
		return fmt.Errorf("failed to handle group: %w", err)
	}
}
