package chats

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMembers lists the members of a chat.
func (r *Resources) HandleGetMembers(ctx context.Context, in GetMembersInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, total, err := r.chats.ListMembers(ctx, in.WorkspaceID, in.ID, a, in.Offset(), in.Limit())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list chat members")
	}
	out := MembersOutput{List: slicesteroid.Map(list, getMemberOutput)}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandlePostMembers adds people to a chat.
func (r *Resources) HandlePostMembers(ctx context.Context, in PostMembersInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	added, err := r.chats.AddMembers(ctx, in.WorkspaceID, in.ID, in.Users, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "add chat members")
	}
	return route.Response{StatusCode: http.StatusOK, Response: AddedMembersOutput{Added: added}}, nil
}

// HandlePatchMember changes the role of a channel member.
func (r *Resources) HandlePatchMember(ctx context.Context, in PatchMemberInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	m, err := r.chats.SetRole(ctx, in.WorkspaceID, in.ID, in.UserID, repository.ChatMemberRole(in.Role), a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "change chat member role")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getMemberOutput(m)}, nil
}

// HandleDeleteMember removes someone from a chat.
func (r *Resources) HandleDeleteMember(ctx context.Context, in DeleteMemberInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.RemoveMember(ctx, in.WorkspaceID, in.ID, in.UserID, a); err != nil {
		return nil, handleErr(ctx, err, "remove chat member")
	}
	return nil, nil
}

// RegisterGetMembersRoute registers GET /{id}/members.
func (r *Resources) RegisterGetMembersRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/members",
		gate(r, r.HandleGetMembers),
		route.WithPagination(),
		route.WithPaginatedResponse(&MembersOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Chat members")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List chat members")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Lists the members of a chat the caller can see, admins first"),
		),
		route.WithScope("chats:read"),
	)
}

// RegisterPostMembersRoute registers POST /{id}/members.
func (r *Resources) RegisterPostMembersRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/members", gate(r, r.HandlePostMembers),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &AddedMembersOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "People added")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add chat members")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds workspace members to a channel (its admins, workspace admins, or members of a public channel or one letting members invite) or a group (any member, up to the group size)",
		)),
	)
}

// RegisterPatchMemberRoute registers PATCH /{id}/members/{user_id}.
func (r *Resources) RegisterPatchMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/members/{user_id}", gate(r, r.HandlePatchMember),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &MemberOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Updated member")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change a channel member's role")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes a channel member an admin or a member (its admins and workspace admins); the last admin keeps the role while others remain",
		)),
	)
}

// RegisterDeleteMemberRoute registers DELETE /{id}/members/{user_id}.
func (r *Resources) RegisterDeleteMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/members/{user_id}", gate(r, r.HandleDeleteMember),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Member removed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a chat member")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Removes someone from a channel (its admins and workspace admins) or a group (workspace admins)")),
	)
}
