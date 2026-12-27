package callbots

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetList lists the calls the caller, a bot, is invited to or in.
func (r *Resources) HandleGetList(ctx context.Context, in ListInput) (route.Response, error) {
	list, err := r.chats.CallsOfBot(ctx, in.WorkspaceID, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list the calls of a bot")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   ListOutput{List: slicesteroid.Map(list, newCallOutput)},
	}, nil
}

// HandleGetOne reads a call of the caller, a bot.
func (r *Resources) HandleGetOne(ctx context.Context, in BotInput) (route.Response, error) {
	c, err := r.chats.CallOfBot(ctx, in.WorkspaceID, in.Bot, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read a call of a bot")
	}
	return route.Response{StatusCode: http.StatusOK, Response: newCallOutput(c)}, nil
}

// HandlePostJoin lets the caller, a bot, in a call.
func (r *Resources) HandlePostJoin(ctx context.Context, in JoinInput) (route.Response, error) {
	if err := r.chats.RequireEnabled(ctx, in.WorkspaceID); err != nil {
		return route.Response{}, handleErr(ctx, err, "check chats are on")
	}
	access, call, err := r.chats.JoinCallAsBot(ctx, chats.JoinBotParams{
		Workspace: in.WorkspaceID, Bot: in.Bot, User: in.User.ID(), Device: in.Device,
		Reason: integrations.LocalizedText(in.Reason), PrivacyURL: integrations.LocalizedText(in.PrivacyURL),
	})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "let a bot in a call")
	}
	out := callsrest.NewCallAccessOutput(access)
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   AccessOutput{Call: newCallOutput(call), SFU: out.SFU, ICEServers: out.ICEServers},
	}, nil
}

// HandlePostLeave makes the caller, a bot, leave a call.
func (r *Resources) HandlePostLeave(ctx context.Context, in BotInput) (http.Header, error) {
	if err := r.chats.LeaveCallAsBot(ctx, in.WorkspaceID, in.Bot, in.User.ID()); err != nil {
		return nil, handleErr(ctx, err, "take a bot out of a call")
	}
	return nil, nil
}

// HandlePostRefuse makes the caller, a bot, refuse the invitation to a call.
func (r *Resources) HandlePostRefuse(ctx context.Context, in RefuseInput) (http.Header, error) {
	if err := r.chats.RefuseCallAsBot(ctx, chats.RefuseBotParams{
		Workspace: in.WorkspaceID, Bot: in.Bot, User: in.User.ID(), Reason: integrations.LocalizedText(in.Reason),
	}); err != nil {
		return nil, handleErr(ctx, err, "refuse the invitation of a bot to a call")
	}
	return nil, nil
}

// RegisterRoutes registers the routes of the bots in calls.
func (r *Resources) RegisterRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	notInvited := route.WithResponse(http.StatusNotFound, resterrors.NewNotFound(),
		loc.GetD(route.SPECS_DOC_DOMAIN, "The bot was not invited to this call"))
	rest.AddRoute(s, ResourceID, http.MethodGet, "/bots", r.HandleGetList,
		route.WithScope("calls:read"),
		route.WithResponse(http.StatusOK, &ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The calls")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a bot's calls")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The calls an integration's bot is invited to or in now. To read when it starts, in case it missed call.invited.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/bots/{bot}", r.HandleGetOne,
		route.WithScope("calls:read"),
		route.WithResponse(http.StatusOK, &CallOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The call")),
		notInvited,
		route.WithResponse(http.StatusGone, resterrors.NewGone(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bot left the call, or it ended")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a bot's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"What a call is about (the channel, the task of a topic with its project, or the calendar event) and who is in it, with whether each lets the bot get their audio. Whatever else the bot may read in the workspace.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/bots/{bot}/join", r.HandlePostJoin,
		route.WithScope("calls:read"),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &AccessOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The call and how to join it")),
		notInvited,
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The reason or the privacy link changed during the call, or it takes no bot any more (BotNotAllowedInThisCall)",
		)),
		route.WithResponse(http.StatusGone, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The invitation expired (BotInvitationExpired), or the bot left the call, or it ended (Gone)",
		)),
		route.WithResponse(http.StatusServiceUnavailable, resterrors.NewNoMediaServer(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "No media server can carry the call for now (NoMediaServer)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Join a call as a bot")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lets a bot in the call it is invited to, within 1 minute of the invitation, and returns the media server token. It gets the audio of the people who accept only. Join again after a lost connection, and before the token expires: the answers stay.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/bots/{bot}/leave", r.HandlePostLeave,
		route.WithScope("calls:read"),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Left")),
		notInvited,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Leave a call as a bot")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes a bot leave a call, which goes on, or refuses an invitation without telling who invited it (see refuse). It cannot come back without another one. Leaving again changes nothing.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/bots/{bot}/refuse", r.HandlePostRefuse,
		route.WithScope("calls:read"),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Refused")),
		notInvited,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Refuse an invitation to a call as a bot")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes a bot refuse the invitation to a call before it joins, so that nobody is asked for their audio. Who invited it gets the notification call.bot_not_joined, with its reason if it gives one. A bot that joined leaves the call instead, without a notification. Refusing again changes nothing.",
		)),
	)
}
