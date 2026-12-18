package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostJoin makes the caller a member of a chat.
func (r *Resources) HandlePostJoin(ctx context.Context, in ChatActionInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.chats.Join(ctx, in.WorkspaceID, in.ID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "join chat")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getChatOutput(c)}, nil
}

// HandlePostLeave removes the caller from a chat.
func (r *Resources) HandlePostLeave(ctx context.Context, in ChatActionInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.Leave(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "leave chat")
	}
	return nil, nil
}

// HandlePatchPrefs changes the caller's preferences for a chat.
func (r *Resources) HandlePatchPrefs(ctx context.Context, in PatchPrefsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	p := module.PrefsParams{Muted: in.Muted, MutedUntil: in.MutedUntil, Hidden: in.Hidden}
	if in.Notify != nil {
		n := repository.ChatNotify(*in.Notify)
		p.Notify = &n
	}
	m, err := r.chats.UpdatePrefs(ctx, in.WorkspaceID, in.ID, a, p)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "update chat preferences")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getMemberOutput(m)}, nil
}

// HandleGetBans lists the bans of a channel.
func (r *Resources) HandleGetBans(ctx context.Context, in GetBansInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, total, err := r.chats.ListBans(ctx, in.WorkspaceID, in.ID, a, in.Offset(), in.Limit())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list chat bans")
	}
	out := BansOutput{List: slicesteroid.Map(list, getBanOutput)}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandlePutBan bans someone from a channel.
func (r *Resources) HandlePutBan(ctx context.Context, in BanInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.Ban(ctx, in.WorkspaceID, in.ID, in.UserID, a); err != nil {
		return nil, handleErr(ctx, err, "ban from chat")
	}
	return nil, nil
}

// HandleDeleteBan lifts a ban.
func (r *Resources) HandleDeleteBan(ctx context.Context, in BanInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.Unban(ctx, in.WorkspaceID, in.ID, in.UserID, a); err != nil {
		return nil, handleErr(ctx, err, "unban from chat")
	}
	return nil, nil
}

// RegisterPostJoinRoute registers POST /{id}/join.
func (r *Resources) RegisterPostJoinRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/join", gate(r, r.HandlePostJoin),
		route.WithResponse(http.StatusOK, &ChatOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The joined chat")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Join a chat")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Joins a public channel the caller is not banned from; workspace admins also join closed channels and groups, which is written to the admin log",
		)),
		route.WithScope("chats:write"),
	)
}

// RegisterPostLeaveRoute registers POST /{id}/leave.
func (r *Resources) RegisterPostLeaveRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/{id}/leave", gate(r, r.HandlePostLeave),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Chat left")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Leave a chat")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Leaves a channel or a group; the last admin of a channel must name another admin first. Direct chats are hidden instead",
		)),
		route.WithScope("chats:write"),
	)
}

// RegisterPatchPrefsRoute registers PATCH /{id}/prefs.
func (r *Resources) RegisterPatchPrefsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/prefs", gate(r, r.HandlePatchPrefs),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &MemberOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's membership")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change my chat preferences")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes the caller's notifications, mute and hidden flag for a chat; the change reaches the caller's other devices",
		)),
	)
}

// RegisterGetBansRoute registers GET /{id}/bans.
func (r *Resources) RegisterGetBansRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/bans", gate(r, r.HandleGetBans),
		route.WithPagination(),
		route.WithPaginatedResponse(&BansOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Channel bans")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List channel bans")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Lists who is banned from a channel, most recent first (its admins and workspace admins)")),
	)
}

// RegisterPutBanRoute registers PUT /{id}/bans/{user_id}.
func (r *Resources) RegisterPutBanRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{id}/bans/{user_id}", gate(r, r.HandlePutBan),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "User banned")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Ban from a channel")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Removes someone from a channel and prevents them from joining again (its admins and workspace admins)")),
	)
}

// RegisterDeleteBanRoute registers DELETE /{id}/bans/{user_id}.
func (r *Resources) RegisterDeleteBanRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/bans/{user_id}", gate(r, r.HandleDeleteBan),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Ban lifted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lift a channel ban")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Lets a banned user join the channel again")),
	)
}
