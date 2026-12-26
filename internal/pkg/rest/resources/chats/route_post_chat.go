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

// HandlePostChat creates a channel (workspace admins) or a group.
func (r *Resources) HandlePostChat(ctx context.Context, in PostChatInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	var c module.ChatWithMember
	if in.Kind == string(repository.ChatKindChannel) {
		visibility := repository.ChatVisibility(in.Visibility)
		if visibility == "" {
			visibility = repository.ChatVisibilityPublic
		}
		c, err = r.chats.CreateChannel(ctx, module.CreateChannelParams{
			Workspace:        in.WorkspaceID,
			Name:             in.Name,
			Description:      in.Description,
			Visibility:       visibility,
			MembersCanInvite: in.MembersCanInvite,
			Members:          in.Members,
			Actor:            a,
		})
	} else {
		c, err = r.chats.CreateGroup(ctx, module.CreateGroupParams{
			Workspace: in.WorkspaceID,
			Name:      in.Name,
			Members:   in.Members,
			Actor:     a,
		})
	}
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "create chat")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getChatOutput(c)}, nil
}

// HandlePostDirect opens the direct chat with someone, creating it the
// first time.
func (r *Resources) HandlePostDirect(ctx context.Context, in PostDirectInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.chats.OpenDirect(ctx, in.WorkspaceID, a, in.User)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "open direct chat")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getChatOutput(c)}, nil
}

// RegisterPostChatRoute registers POST /.
func (r *Resources) RegisterPostChatRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/", gate(r, r.HandlePostChat),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &ChatOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Created chat")),
		route.WithResponse(http.StatusForbidden, resterrors.NewForbidden(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Only workspace admins create channels")),
		route.WithResponse(http.StatusConflict, resterrors.NewConflict(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Another channel already has this name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a channel or a group")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Creates a channel (workspace admins only; the creator becomes its admin) or a group of 3 people or more, up to the workspace's group size. Groups and private channels are end-to-end encrypted: they need the caller's encryption identity and a workspace allowing private chats, and their other members are pending until the caller's client adds them to the MLS group",
		)),
	)
}

// RegisterPostDirectRoute registers POST /direct.
func (r *Resources) RegisterPostDirectRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/direct", gate(r, r.HandlePostDirect),
		route.WithScope("chats:write"),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ChatOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The direct chat")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open a direct chat")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the caller's direct chat with another workspace member, creating it the first time; a hidden one shows again. Direct chats are end-to-end encrypted: creating one needs the caller's encryption identity and a workspace allowing private chats, and the other person is pending until the caller's client adds them to the MLS group. A direct chat with an integration's bot is not encrypted (closed visibility, both members active at once, plain messages, each one sent to the bot's integration): it needs neither. An integration's bot opens one with a person so. Two bots cannot have one (409)",
		)),
	)
}
