package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetChat returns a chat the caller can see.
func (r *Resources) HandleGetChat(ctx context.Context, in GetChatInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.chats.Get(ctx, in.WorkspaceID, in.ID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "get chat")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getChatOutput(c)}, nil
}

// HandlePatchChat changes a chat.
func (r *Resources) HandlePatchChat(ctx context.Context, in PatchChatInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	p := module.UpdateParams{
		Name:             in.Name,
		Description:      in.Description,
		MembersCanInvite: in.MembersCanInvite,
		Archived:         in.Archived,
		Actor:            a,
	}
	if in.Visibility != nil {
		v := repository.ChatVisibility(*in.Visibility)
		p.Visibility = &v
	}
	c, err := r.chats.Update(ctx, in.WorkspaceID, in.ID, p)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "update chat")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getChatOutput(c)}, nil
}

// HandleDeleteChat deletes a channel or a group.
func (r *Resources) HandleDeleteChat(ctx context.Context, in DeleteChatInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.Delete(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "delete chat")
	}
	return nil, nil
}

// RegisterGetChatRoute registers GET /{id}.
func (r *Resources) RegisterGetChatRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}", gate(r, r.HandleGetChat),
		route.WithResponse(http.StatusOK, &ChatOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Chat information")),
		route.WithResponse(http.StatusNotFound, resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such chat, or not visible to the caller")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a chat")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns a chat the caller can see (a member, a public channel, or any chat for workspace admins), with the caller's membership",
		)),
		route.WithScope("chats:read"),
	)
}

// RegisterPatchChatRoute registers PATCH /{id}.
func (r *Resources) RegisterPatchChatRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}", gate(r, r.HandlePatchChat),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ChatOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Updated chat")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a chat")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes a channel (its admins and workspace admins) or a group (any member renames it, workspace admins archive it). Direct chats and topics cannot be changed",
		)),
	)
}

// RegisterDeleteChatRoute registers DELETE /{id}.
func (r *Resources) RegisterDeleteChatRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}", gate(r, r.HandleDeleteChat),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Chat deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a chat")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Deletes a channel (its admins and workspace admins) or a group (workspace admins) with all its messages")),
	)
}
