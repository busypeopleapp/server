package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMembers handles searching active members of the session
// workspace. All filters are optional (combined with AND); the request
// must carry the `x-busypeople-workspace` header and the caller must
// be an active member of that workspace (the auth check is performed
// by the embedded `AuthenticatedWorkspaceUser` middleware).
//
// Project-scoped membership lives at `GET /projects/{id}/members` —
// that route reports project-level admin flags, which this one
// cannot do without conflating the two `is_admin` columns.
func (r *Resources) HandleGetMembers(ctx context.Context, in GetMembersInput) (route.Response, error) {
	params := wsPkg.SearchMembersParams{
		Workspace: in.WorkspaceID,
		AdminOnly: in.Admin,
		Order:     wsPkg.MembersOrder(in.Order),
		Exclude:   in.Exclude,
		Limit:     in.Limit(),
		Offset:    in.Offset(),
		Kind:      wsPkg.MemberKind(in.Kind),
		CallBots:  in.CanJoinCalls,
	}
	if in.Text != "" {
		params.Text = &in.Text
	}
	if in.Email != "" {
		params.Email = &in.Email
	}
	if in.NotInGroup.Valid {
		params.NotInGroup = &in.NotInGroup.IDV7
	}
	if in.NotInProject.Valid {
		params.NotInProject = &in.NotInProject.IDV7
	}
	if in.NotInProjectGroup.Valid {
		params.NotInProjectGroup = &in.NotInProjectGroup.IDV7
	}
	if in.NotInChat.Valid {
		params.NotInChat = &in.NotInChat.IDV7
	}

	res, total, err := r.searchMembers(ctx, params)
	if err != nil {
		return route.Response{}, err
	}

	list, err := r.withBots(ctx, in.WorkspaceID, slicesteroid.Map(res, NewWorkspaceMemberOutput))
	if err != nil {
		return route.Response{}, err
	}
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		WorkspaceMembersOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetMembersRoute registers GET /members.
func (r *Resources) RegisterGetMembersRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/members",
		r.HandleGetMembers,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&WorkspaceMembersOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Workspace members list"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search workspace members")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Search active members of the session workspace, optionally filtered by name, email or admin role, leaving out the members of a group, a project or a chat, or given users, and sorted by name, join date or admins first. Removed members are left out.",
			),
		),
		route.WithAnyIntegration(),
	)
}

// searchMembers searches the members of a workspace: no bot joins calls
// while integrations are off.
func (r *Resources) searchMembers(
	ctx context.Context,
	params wsPkg.SearchMembersParams,
) ([]wsPkg.WorkspaceMember, int64, error) {
	if params.CallBots {
		err := r.integrations.Availability(ctx, params.Workspace)
		if errors.Is(err, integrations.ErrUnavailable) {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, fmt.Errorf("failed to read whether integrations are on: %w", err)
		}
	}
	res, total, err := r.ws.SearchMembers(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to search workspace members: %w", err)
	}
	return res, total, nil
}
