package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostCallBot invites a bot to a call.
func (r *Resources) HandlePostCallBot(ctx context.Context, in PostCallBotInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	invited, err := r.chats.InviteBot(ctx, in.WorkspaceID, in.ID, in.CallID,
		module.InviteBotParams{Bot: in.Bot, Project: in.Project}, a)
	if err != nil {
		return route.Response{}, callBotErr(ctx, err, "invite a bot to a call")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: callsrest.NewBotInvitationOutput(invited)}, nil
}

// HandleDeleteCallBot removes a bot from a call.
func (r *Resources) HandleDeleteCallBot(ctx context.Context, in CallBotInput) (http.Header, error) {
	if err := r.chats.RemoveBot(ctx, in.WorkspaceID, in.ID, in.CallID, in.Bot,
		userActor(in.AuthenticatedWorkspaceUser)); err != nil {
		return nil, callBotErr(ctx, err, "remove a bot from a call")
	}
	return nil, nil
}

// HandleGetCallConsent reads what the caller answered to the bots of a call.
func (r *Resources) HandleGetCallConsent(ctx context.Context, in CallInput) (route.Response, error) {
	list, err := r.chats.CallConsents(ctx, in.WorkspaceID, in.ID, in.CallID,
		callReader(ctx, in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, consentErr(ctx, err, "read the consents of a call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewConsentsOutput(list)}, nil
}

// HandlePutCallConsent answers a bot of a call.
func (r *Resources) HandlePutCallConsent(ctx context.Context, in PutCallConsentInput) (route.Response, error) {
	c, err := r.chats.AnswerCallBot(ctx, in.WorkspaceID, in.ID, in.CallID, in.Bot,
		repository.ChatCallBotAnswer(in.Answer), callReader(ctx, in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, consentErr(ctx, err, "answer a bot of a call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewConsentOutput(c)}, nil
}

// RegisterCallBotsRoutes registers the routes of the bots in calls, for the
// people of the workspace.
func (r *Resources) RegisterCallBotsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/calls/{call_id}/bots", gate(r, r.HandlePostCallBot),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &callsrest.BotInvitationOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bot, invited")),
		route.WithResponse(http.StatusForbidden, resterrors.NewNotAllowedToManageBot(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The caller did not start the call (NotAllowedToManageBot)")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The call has a bot already (BotAlreadyInCall), takes none (BotNotAllowedInThisCall) or ended, or this member is not a bot that joins calls now (BotCannotJoinCalls)",
		)),
		route.WithResponse(http.StatusServiceUnavailable, resterrors.NewNoMediaServer(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The media server of the call takes no bot (NoMediaServer)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Invite a bot to a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Invites an integration's bot (can_join_calls) to a call going on of a public or closed channel, or of a topic: one per call. For who started the call, even once they left it. The bot needs not be in the channel. It has 1 minute to join, else who invited it gets a notification. It gets the audio of the people who accept only, each asked at every call.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/calls/{call_id}/bots/{bot}",
		gate(r, r.HandleDeleteCallBot),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Removed")),
		route.WithResponse(http.StatusForbidden, resterrors.NewNotAllowedToManageBot(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The caller did not start the call (NotAllowedToManageBot)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a bot from a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Takes a bot out of a call at once, or cancels its invitation. For who started the call. Removing it again changes nothing.",
		)),
		route.WithAllowedInReadOnly(),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/calls/{call_id}/consent", gate(r, r.HandleGetCallConsent),
		route.WithResponse(http.StatusOK, &callsrest.ConsentsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bots that joined, and the caller's answers")),
		route.WithResponse(http.StatusConflict, resterrors.NewConsentNotInCall(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The caller has no device in the call (ConsentNotInCall)")),
		route.WithResponse(http.StatusGone, resterrors.NewConsentBotGone(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The call ended (ConsentBotGone)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read who a call's bots hear")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"For each bot that joined a call the caller is in: why it joined, its privacy terms, the caller's own answer, and the people whose audio it gets. Read it again on the media server's bots_changed frame, and after joining.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/calls/{call_id}/bots/{bot}/consent",
		gate(r, r.HandlePutCallConsent),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &callsrest.ConsentOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The answer")),
		route.WithResponse(http.StatusConflict, resterrors.NewConsentNotInCall(), loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The caller has no device in the call (ConsentNotInCall), to accept, or never had one, to refuse",
		)),
		route.WithResponse(http.StatusGone, resterrors.NewConsentBotGone(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bot left, or the call ended (ConsentBotGone)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Let a bot hear you, or not")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells whether the caller lets a bot get their audio, on all their devices, for this call. They may change their mind at any time. The bot is told; the other people see whose audio it gets, never who refused.",
		)),
		route.WithAllowedInReadOnly(),
	)
}

// callReader is who reads the consents of a call, in their language.
func callReader(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) module.CallReader {
	return module.CallReader{User: in.User.ID(), Locale: locale.GetID(ctx)}
}

func callBotErr(ctx context.Context, err error, what string) error {
	if restErr := callsrest.BotError(ctx, err); restErr != nil {
		return restErr
	}
	return handleErr(ctx, err, what)
}

func consentErr(ctx context.Context, err error, what string) error {
	if restErr := callsrest.ConsentError(ctx, err); restErr != nil {
		return restErr
	}
	return handleErr(ctx, err, what)
}
