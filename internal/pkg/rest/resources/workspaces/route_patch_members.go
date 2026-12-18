package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchMember changes the workspace names and the position of a
// member of the session workspace, and returns the member.
func (r *Resources) HandlePatchMember(ctx context.Context, in PatchMemberInput) (route.Response, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return route.Response{}, err
	}
	return r.updateMember(ctx, in.WorkspaceID, in.UserID, module.MemberUpdate{
		Names: module.MemberNames{
			Title:      in.Title,
			FirstName:  in.FirstName,
			MiddleName: in.MiddleName,
			LastName:   in.LastName,
			NickName:   in.NickName,
		},
		Position: patchedPosition(in.Position),
	})
}

// HandlePatchMyMember changes the caller's own position in the session
// workspace, and returns them as a member.
func (r *Resources) HandlePatchMyMember(ctx context.Context, in PatchMyMemberInput) (route.Response, error) {
	return r.updateMember(ctx, in.WorkspaceID, in.User.ID(), module.MemberUpdate{
		Position: patchedPosition(in.Position),
	})
}

// RegisterPatchMemberRoute registers PATCH /members/me, then PATCH
// /members/{user_id}: the literal path first, so that it wins.
func (r *Resources) RegisterPatchMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPatch, "/members/me",
		r.HandlePatchMyMember,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &WorkspaceMemberOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated member")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Position too long")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update my position")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Change the caller's own position in the session workspace (up to 100 characters, on one line: line breaks become spaces); an empty string or null clears it. Any active member; names stay for workspace admins.",
		)),
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPatch, "/members/{user_id}",
		r.HandlePatchMember,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &WorkspaceMemberOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated member")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a member of the workspace")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid names or position")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update workspace member")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Change the workspace names and the position of a member: a field left out is unchanged, an empty string clears it, except first_name and last_name which cannot be cleared; null clears the position too.",
		)),
	)
}

// updateMember applies a change to a member, and returns the member.
func (r *Resources) updateMember(
	ctx context.Context,
	workspace, user types.IDV7,
	update module.MemberUpdate,
) (route.Response, error) {
	loc := locale.Get(ctx)
	err := r.ws.UpdateMember(ctx, workspace, user, update)
	var nameErr *module.MemberNameError
	switch {
	case errors.As(err, &nameErr):
		return route.Response{}, memberNameError(loc, nameErr)
	case errors.Is(err, module.ErrNotMember):
		return route.Response{}, resterrors.NewNotFound(loc.Get("user is not a member of this workspace"))
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to update member: %w", err)
	}
	m, err := r.ws.GetMember(ctx, workspace, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the member: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: NewWorkspaceMemberOutput(m)}, nil
}

// patchedPosition is the position change of a patch: nil when left out,
// empty to clear it (null or "").
func patchedPosition(p types.Patch[string]) *string {
	if !p.Set {
		return nil
	}
	if p.Value == nil {
		return new("")
	}
	return p.Value
}
