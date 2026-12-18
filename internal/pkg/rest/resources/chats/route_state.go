package chats

import (
	"context"
	"net/http"
	"net/url"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutReaction adds the caller's reaction to a message.
func (r *Resources) HandlePutReaction(ctx context.Context, in ReactionInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.AddReaction(ctx, in.WorkspaceID, in.ID, in.MessageID, emoji(in.Emoji), a); err != nil {
		return nil, handleErr(ctx, err, "add reaction")
	}
	return nil, nil
}

// HandleDeleteReaction removes the caller's reaction from a message.
func (r *Resources) HandleDeleteReaction(ctx context.Context, in ReactionInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.RemoveReaction(ctx, in.WorkspaceID, in.ID, in.MessageID, emoji(in.Emoji), a); err != nil {
		return nil, handleErr(ctx, err, "remove reaction")
	}
	return nil, nil
}

// HandlePostRead moves the caller's read position in a chat.
func (r *Resources) HandlePostRead(ctx context.Context, in PostReadInput) (route.Response, error) {
	pos, err := r.chats.MarkRead(ctx, in.WorkspaceID, in.ID, in.Seq, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "mark chat read")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   ReadOutput{LastReadSeq: numbers.Unsigned[uint64](pos)},
	}, nil
}

// HandlePostThreadRead moves the caller's read position in a thread.
func (r *Resources) HandlePostThreadRead(ctx context.Context, in PostThreadReadInput) (route.Response, error) {
	pos, err := r.chats.MarkThreadRead(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		in.Seq,
		userActor(in.AuthenticatedWorkspaceUser),
	)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "mark thread read")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   ReadOutput{LastReadSeq: numbers.Unsigned[uint64](pos)},
	}, nil
}

// HandleGetEvents reads the changes of a chat after a seq.
func (r *Resources) HandleGetEvents(ctx context.Context, in GetEventsInput) (route.Response, error) {
	list, more, err := r.chats.Events(
		ctx,
		in.WorkspaceID,
		in.ID,
		userActor(in.AuthenticatedWorkspaceUser),
		in.After,
		in.Limit,
	)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read chat changes")
	}
	return route.Response{StatusCode: http.StatusOK, Response: EventsOutput{
		List: slicesteroid.Map(list, getEventOutput),
		More: more,
	}}, nil
}

// HandleGetSync reads the state of the caller's chats.
func (r *Resources) HandleGetSync(ctx context.Context, in GetSyncInput) (route.Response, error) {
	list, err := r.chats.Sync(ctx, in.WorkspaceID, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "sync chats")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   SyncOutput{List: slicesteroid.Map(list, getSyncEntryOutput)},
	}, nil
}

// RegisterPutReactionRoute registers PUT /{id}/messages/{message_id}/reactions/{emoji}.
func (r *Resources) RegisterPutReactionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{id}/messages/{message_id}/reactions/{emoji}",
		gate(r, r.HandlePutReaction),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Reaction added")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "React to a message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds the caller's reaction, one Unicode emoji or :shortcode: of a custom emoji of the workspace, to a message; at most 50 distinct emoji per message. Reacting twice with the same emoji does nothing.",
		)),
		route.WithScope("chats:write"),
	)
}

// RegisterDeleteReactionRoute registers DELETE /{id}/messages/{message_id}/reactions/{emoji}.
func (r *Resources) RegisterDeleteReactionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/messages/{message_id}/reactions/{emoji}",
		gate(r, r.HandleDeleteReaction),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Reaction removed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a reaction")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Removes the caller's reaction from a message")),
		route.WithScope("chats:write"),
	)
}

// RegisterPostReadRoute registers POST /{id}/read.
func (r *Resources) RegisterPostReadRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/read", gate(r, r.HandlePostRead),
		route.WithAllowedInReadOnly(),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ReadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Read position")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Mark a chat read")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Moves the caller's read position forward, never past the chat's last change. The caller's other devices are told live.",
		)),
	)
}

// RegisterPostThreadReadRoute registers POST /{id}/threads/{message_id}/read.
func (r *Resources) RegisterPostThreadReadRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/threads/{message_id}/read", gate(r, r.HandlePostThreadRead),
		route.WithAllowedInReadOnly(),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ReadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Read position")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Mark a thread read")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Moves the caller's read position in a thread they follow forward",
		)),
	)
}

// RegisterGetEventsRoute registers GET /{id}/events.
func (r *Resources) RegisterGetEventsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/events", gate(r, r.HandleGetEvents),
		route.WithResponse(http.StatusOK, &EventsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Changes")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Catch up on a chat")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the changes of a chat after a seq, oldest first, to a member, or to anyone in the workspace for a public channel but those banned from it. Beyond the workspace's sync window the answer is 410: reload the latest messages instead.",
		)),
	)
}

// RegisterGetSyncRoute registers GET /sync.
func (r *Resources) RegisterGetSyncRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/sync", gate(r, r.HandleGetSync),
		route.WithResponse(http.StatusOK, &SyncOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Chats state")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Sync chats")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns, for each chat of the caller, its last change, the caller's read position and unread counts, in one call",
		)),
	)
}

// emoji decodes an emoji path parameter, which clients URL-encode.
func emoji(raw string) string {
	if decoded, err := url.PathUnescape(raw); err == nil {
		return decoded
	}
	return raw
}
