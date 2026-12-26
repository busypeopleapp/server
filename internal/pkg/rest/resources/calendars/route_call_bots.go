package calendars

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostEventCallBot invites a bot to the call of an event.
func (r *Resources) HandlePostEventCallBot(ctx context.Context, in PostEventCallBotInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	invited, err := r.calendars.InviteBot(ctx, in.WorkspaceID, in.ID, in.Occurrence,
		chats.InviteBotParams{Bot: in.Bot, Project: in.Project}, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "invite a bot to the call of an event")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: callsrest.NewBotInvitationOutput(invited)}, nil
}

// HandleDeleteEventCallBot removes a bot from the call of an event.
func (r *Resources) HandleDeleteEventCallBot(ctx context.Context, in EventCallBotInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.RemoveBot(ctx, in.WorkspaceID, in.ID, in.Occurrence, in.Bot, a); err != nil {
		return nil, handleErr(ctx, err, "remove a bot from the call of an event")
	}
	return nil, nil
}

// HandleGetEventCallConsent reads what the caller answered to the bots of
// the call of an event.
func (r *Resources) HandleGetEventCallConsent(ctx context.Context, in EventCallInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.calendars.CallConsents(ctx, in.WorkspaceID, in.ID, in.Occurrence, locale.GetID(ctx), a)
	if err != nil {
		return route.Response{}, consentErr(ctx, err, "read the consents of the call of an event")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewConsentsOutput(list)}, nil
}

// HandlePutEventCallConsent answers a bot of the call of an event.
func (r *Resources) HandlePutEventCallConsent(
	ctx context.Context,
	in PutEventCallConsentInput,
) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.AnswerCallBot(ctx, in.WorkspaceID, in.ID, in.Occurrence, in.Bot,
		repository.ChatCallBotAnswer(in.Answer), locale.GetID(ctx), a)
	if err != nil {
		return route.Response{}, consentErr(ctx, err, "answer a bot of the call of an event")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewConsentOutput(c)}, nil
}

// RegisterEventCallBotsRoutes registers the routes of the bots in the calls
// of events, for the people of the workspace.
func (r *Resources) RegisterEventCallBotsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/events/{id}/call/bots", r.HandlePostEventCallBot,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &callsrest.BotInvitationOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bot, invited")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The caller neither started the call nor created the event (NotAllowedToManageBot), or is not invited to it",
		)),
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The call has a bot already (BotAlreadyInCall), or this member is not a bot that joins calls now (BotCannotJoinCalls)",
		)),
		route.WithResponse(http.StatusServiceUnavailable, resterrors.NewNoMediaServer(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The media server of the call takes no bot (NoMediaServer)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Invite a bot to an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Invites an integration's bot (can_join_calls) to the call going on of an event: one per call. For who started the call and the event's creator, even when they are not in it. A bot among the attendees is invited by the server when the call starts. It has 1 minute to join, else who invited it gets a notification. It gets the audio of the people who accept only, each asked at every call.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/events/{id}/call/bots/{bot}", r.HandleDeleteEventCallBot,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Removed")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The caller neither started the call nor created the event (NotAllowedToManageBot), or is not invited to it",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a bot from an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Takes a bot out of the call of an event at once, or cancels its invitation. For who started the call and the event's creator. The server does not invite it to the call of this occurrence again; they can. Removing it again changes nothing.",
		)),
		route.WithAllowedInReadOnly(),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/events/{id}/call/consent", r.HandleGetEventCallConsent,
		route.WithResponse(http.StatusOK, &callsrest.ConsentsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bots that joined, and the caller's answers")),
		route.WithResponse(http.StatusConflict, resterrors.NewConsentNotInCall(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The caller has no device in the call (ConsentNotInCall)")),
		route.WithResponse(http.StatusGone, resterrors.NewConsentBotGone(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The call ended (ConsentBotGone)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read who the bots of an event's call hear")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"For each bot that joined a call the caller is in: why it joined, its privacy terms, the caller's own answer, and the people whose audio it gets. Read it again on the media server's bots_changed frame, and after joining.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/events/{id}/call/bots/{bot}/consent", r.HandlePutEventCallConsent,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &callsrest.ConsentOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The answer")),
		route.WithResponse(http.StatusConflict, resterrors.NewConsentNotInCall(), loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The caller has no device in the call (ConsentNotInCall), to accept, or never had one, to refuse",
		)),
		route.WithResponse(http.StatusGone, resterrors.NewConsentBotGone(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bot left, or the call ended (ConsentBotGone)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Let a bot of an event's call hear you, or not")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells whether the caller lets a bot get their audio, on all their devices, for this call. They may change their mind at any time. The bot is told; the other people see whose audio it gets, never who refused.",
		)),
		route.WithAllowedInReadOnly(),
	)
}

func consentErr(ctx context.Context, err error, what string) error {
	if restErr := callsrest.ConsentError(ctx, err); restErr != nil {
		return restErr
	}
	return handleErr(ctx, err, what)
}
