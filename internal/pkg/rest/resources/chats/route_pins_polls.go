package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetPins lists the pinned messages of a chat.
func (r *Resources) HandleGetPins(ctx context.Context, in GetChatInput) (route.Response, error) {
	pins, err := r.chats.Pins(ctx, in.WorkspaceID, in.ID, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list pinned messages")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response: PinsOutput{
			List: slicesteroid.Map(pins, func(p module.Pin) PinOutput { return r.pinOutput(ctx, p) }),
		},
	}, nil
}

// HandlePutPin pins a message.
func (r *Resources) HandlePutPin(ctx context.Context, in MessageInput) (http.Header, error) {
	if err := r.chats.PinMessage(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "pin message")
	}
	return nil, nil
}

// HandleDeletePin unpins a message.
func (r *Resources) HandleDeletePin(ctx context.Context, in MessageInput) (http.Header, error) {
	if err := r.chats.UnpinMessage(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "unpin message")
	}
	return nil, nil
}

// HandlePutVotes replaces the caller's votes on a poll.
func (r *Resources) HandlePutVotes(ctx context.Context, in PutVotesInput) (http.Header, error) {
	if err := r.chats.Vote(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		in.Options,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "vote")
	}
	return nil, nil
}

// HandleDeleteVotes retracts the caller's votes on a poll.
func (r *Resources) HandleDeleteVotes(ctx context.Context, in MessageInput) (http.Header, error) {
	if err := r.chats.Vote(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		nil,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "retract votes")
	}
	return nil, nil
}

// HandlePostClosePoll closes a poll.
func (r *Resources) HandlePostClosePoll(ctx context.Context, in MessageInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.ClosePoll(ctx, in.WorkspaceID, in.ID, in.MessageID, a); err != nil {
		return nil, handleErr(ctx, err, "close poll")
	}
	return nil, nil
}

// HandlePostPollOption adds an option to a poll.
func (r *Resources) HandlePostPollOption(ctx context.Context, in PostPollOptionInput) (route.Response, error) {
	added, err := r.chats.AddPollOption(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		in.Text,
		userActor(in.AuthenticatedWorkspaceUser),
	)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "add poll option")
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   PollOptionAddedOutput{Index: numbers.Unsigned[uint](added.Index), Text: added.Text},
	}, nil
}

// RegisterGetPinsRoute registers GET /{id}/pins.
func (r *Resources) RegisterGetPinsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/pins", gate(r, r.HandleGetPins),
		route.WithResponse(http.StatusOK, &PinsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Pinned messages")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List pinned messages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the pinned messages of a chat, most recently pinned first. Members, and anyone in the workspace for a public channel but those banned from it.",
		)),
		route.WithScope("chats:read"),
	)
}

// RegisterPutPinRoute registers PUT /{id}/messages/{message_id}/pin.
func (r *Resources) RegisterPutPinRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{id}/messages/{message_id}/pin", gate(r, r.HandlePutPin),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Message pinned")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Pin a message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Pins a message of a chat; any member can, up to 100 pinned messages per chat",
		)),
	)
}

// RegisterDeletePinRoute registers DELETE /{id}/messages/{message_id}/pin.
func (r *Resources) RegisterDeletePinRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{id}/messages/{message_id}/pin",
		gate(r, r.HandleDeletePin),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Message unpinned")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unpin a message")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Unpins a message of a chat; any member can")),
	)
}

// RegisterPutVotesRoute registers PUT /{id}/messages/{message_id}/votes.
func (r *Resources) RegisterPutVotesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{id}/messages/{message_id}/votes", gate(r, r.HandlePutVotes),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Votes recorded")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Vote on a poll")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Replaces the caller's votes on an open poll by the chosen options",
		)),
	)
}

// RegisterDeleteVotesRoute registers DELETE /{id}/messages/{message_id}/votes.
func (r *Resources) RegisterDeleteVotesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{id}/messages/{message_id}/votes",
		gate(r, r.HandleDeleteVotes),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Votes retracted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Retract votes")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Retracts the caller's votes on an open poll")),
	)
}

// RegisterPostClosePollRoute registers POST /{id}/messages/{message_id}/close.
func (r *Resources) RegisterPostClosePollRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/messages/{message_id}/close",
		gate(r, r.HandlePostClosePoll),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Poll closed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Close a poll")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Closes a poll before its closing date: its author, the chat's admins and workspace admins can",
		)),
	)
}

// RegisterPostPollOptionRoute registers POST /{id}/messages/{message_id}/options.
func (r *Resources) RegisterPostPollOptionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/messages/{message_id}/options",
		gate(r, r.HandlePostPollOption),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&PollOptionAddedOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The added option"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a poll option")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds an option at the end of an open poll whose author lets those who answer add options; it does not vote for it",
		)),
	)
}
