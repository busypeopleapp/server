package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/chats"
	groupsPkg "busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// DefaultPrincipalsLimit is how many principals of each kind
// GET /principals returns when no limit is given.
const DefaultPrincipalsLimit = 10

// HandleGetPrincipals searches what access can be granted to, in the
// session workspace: members, groups, projects (their members or
// admins) and chats (their participants), each by name.
//
// Projects are those the caller can see (private ones: members and
// workspace admins only); chats are those the caller takes part in and
// the public channels, but direct chats.
func (r *Resources) HandleGetPrincipals(ctx context.Context, in GetPrincipalsInput) (route.Response, error) {
	limit := in.Limit
	if limit == 0 {
		limit = DefaultPrincipalsLimit
	}
	var text *string
	if in.Query != "" {
		text = &in.Query
	}
	admin, err := in.Workspace.IsAdmin(ctx, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}

	out := PrincipalsOutput{}
	if out.WorkspaceMembersCount, err = r.ws.MembersCount(ctx, in.WorkspaceID); err != nil {
		return route.Response{}, fmt.Errorf("failed to count workspace members: %w", err)
	}
	members, _, err := r.ws.SearchMembers(ctx, module.SearchMembersParams{
		Workspace: in.WorkspaceID, Text: text, Order: module.MembersOrderName, Limit: limit,
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search workspace members: %w", err)
	}
	if out.Members, err = r.withBots(
		ctx,
		in.WorkspaceID,
		slicesteroid.Map(members, NewWorkspaceMemberOutput),
	); err != nil {
		return route.Response{}, err
	}
	groups, _, err := r.groups.List(ctx, groupsPkg.ListParams{Workspace: in.WorkspaceID, Text: text, Limit: limit})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search groups: %w", err)
	}
	out.Groups = slicesteroid.Map(groups, getPrincipalGroupOutput)
	projectList, _, err := r.projects.List(ctx, projects.ListParams{
		Workspace: in.WorkspaceID, Name: text, Caller: in.Session.User, CallerIsWorkspaceAdmin: admin, Limit: limit,
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search projects: %w", err)
	}
	out.Projects = slicesteroid.Map(projectList, getPrincipalProjectOutput)
	chatList, err := r.chats.SearchGrantable(ctx, in.WorkspaceID, in.Session.User, in.Query, limit)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search chats: %w", err)
	}
	out.Chats = slicesteroid.Map(chatList, getPrincipalChatOutput)
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetPrincipalsRoute registers GET /principals.
func (r *Resources) RegisterGetPrincipalsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/principals", r.HandleGetPrincipals,
		route.WithResponse(http.StatusOK, &PrincipalsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"Members, groups, projects and chats matching the search")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search principals")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Search what access can be granted to in the session workspace, by name: members, groups, projects (their members or admins) and chats (their participants), up to `limit` of each. Projects are those the caller can see; chats are those the caller takes part in and the public channels, but direct chats. Also gives the number of workspace members, for \"everyone in the workspace\".",
		)),
	)
}

// getPrincipalGroupOutput maps a group found as a principal.
func getPrincipalGroupOutput(g groupsPkg.Group) PrincipalGroupOutput {
	return PrincipalGroupOutput{ID: g.ID, Name: g.Name, MembersCount: g.MembersCount}
}

// getPrincipalProjectOutput maps a project found as a principal.
func getPrincipalProjectOutput(p projects.Project) PrincipalProjectOutput {
	return PrincipalProjectOutput{
		ID:           p.ID(),
		Name:         p.Name(),
		LucideIcon:   p.LucideIcon(),
		Private:      p.Private(),
		MembersCount: p.MemberCount(),
		AdminsCount:  p.AdminCount(),
	}
}

// getPrincipalChatOutput maps a chat found as a principal.
func getPrincipalChatOutput(c chats.Chat) PrincipalChatOutput {
	return PrincipalChatOutput{
		ID:           c.ID,
		Kind:         string(c.Kind),
		Visibility:   string(c.Visibility),
		Name:         c.Name,
		MembersCount: c.MembersCount,
	}
}
