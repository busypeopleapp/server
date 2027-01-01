package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMessages reads a page of a chat's timeline.
func (r *Resources) HandleGetMessages(ctx context.Context, in GetMessagesInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	p := module.MessagesParams{Limit: in.Limit}
	switch {
	case in.Around.Valid:
		p.Around = &in.Around.IDV7
	case in.After >= 0:
		p.After = &in.After
	case in.Before > 0:
		p.Before = &in.Before
	}
	list, err := r.chats.Messages(ctx, in.WorkspaceID, in.ID, a, p)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list chat messages")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   MessagesOutput{List: r.messageOutputs(ctx, list)},
	}, nil
}

// HandlePostMessage posts a message.
func (r *Resources) HandlePostMessage(ctx context.Context, in PostMessageInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	p := module.SendParams{
		ID:         in.MessageID,
		Body:       in.Body,
		ThreadRoot: in.ThreadRoot,
		ReplyTo:    in.ReplyTo,
		Files:      in.Files,
		Ciphertext: in.Ciphertext,
		Epoch:      in.Epoch,
		Generation: in.Generation,
		Actions:    messageActions(in.Actions),
		Dimmed:     in.Dimmed,
		Actor:      a,
	}
	if in.Voice != nil {
		p.Voice = &module.Voice{DurationMs: in.Voice.DurationMs, Waveform: in.Voice.Waveform}
	}
	if in.Poll != nil {
		p.Poll = &module.PollParams{
			Options:     in.Poll.Options,
			Multiple:    in.Poll.Multiple,
			Anonymous:   in.Poll.Anonymous,
			OpenOptions: in.Poll.OpenOptions,
			ClosesAt:    in.Poll.ClosesAt,
		}
	}
	msg, err := r.chats.Send(ctx, in.WorkspaceID, in.ID, p)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "post chat message")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: r.messageOutput(ctx, msg)}, nil
}

// HandlePatchMessage edits a message.
func (r *Resources) HandlePatchMessage(ctx context.Context, in PatchMessageInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	var msg module.Message
	if in.Ciphertext != nil {
		if in.Files != nil {
			return route.Response{}, handleErr(ctx, module.ErrFilesFixed, "edit chat message")
		}
		if in.Dimmed != nil {
			return route.Response{}, handleErr(ctx, module.ErrDimmedNotAllowed, "edit chat message")
		}
		msg, err = r.chats.EditEncrypted(ctx, in.WorkspaceID, in.ID, in.MessageID, module.EncryptedEdit{
			Ciphertext: in.Ciphertext, Epoch: in.Epoch, Generation: in.Generation,
		}, a)
	} else {
		p := module.EditParams{Actions: messageActions(in.Actions), Files: in.Files, Dimmed: in.Dimmed}
		if in.Body != "" || (in.Actions == nil && in.Files == nil && in.Dimmed == nil) {
			p.Body = &in.Body
		}
		msg, err = r.chats.EditMessage(ctx, in.WorkspaceID, in.ID, in.MessageID, p, a)
	}
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "edit chat message")
	}
	out := r.messageOutput(ctx, msg)
	// Always there, even empty: servers that cannot change them leave the
	// files out of this answer, which is how a client tells.
	if out.Files == nil {
		out.Files = []AttachmentOutput{}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleDeleteMessage deletes a message.
func (r *Resources) HandleDeleteMessage(ctx context.Context, in MessageInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.DeleteMessage(ctx, in.WorkspaceID, in.ID, in.MessageID, a); err != nil {
		return nil, handleErr(ctx, err, "delete chat message")
	}
	return nil, nil
}

// HandleGetThread reads a thread.
func (r *Resources) HandleGetThread(ctx context.Context, in GetThreadInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	root, replies, err := r.chats.Thread(ctx, in.WorkspaceID, in.ID, in.MessageID, a, in.After, in.Limit)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read thread")
	}
	return route.Response{StatusCode: http.StatusOK, Response: ThreadOutput{
		Root:    r.messageOutput(ctx, root),
		Replies: r.messageOutputs(ctx, replies),
	}}, nil
}

// HandleGetMessageEdits reads the edit history of a message.
func (r *Resources) HandleGetMessageEdits(ctx context.Context, in MessageInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	h, err := r.chats.MessageEdits(ctx, in.WorkspaceID, in.ID, in.MessageID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read message history")
	}
	return route.Response{StatusCode: http.StatusOK, Response: MessageHistoryOutput{
		Message: r.messageOutput(ctx, h.Message),
		Edits:   slicesteroid.Map(h.Edits, getMessageEditOutput),
	}}, nil
}

// RegisterGetMessagesRoute registers GET /{id}/messages.
func (r *Resources) RegisterGetMessagesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/messages", gate(r, r.HandleGetMessages),
		route.WithResponse(http.StatusOK, &MessagesOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Messages")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List chat messages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns a page of a chat's main timeline (thread replies left out), oldest first: the latest messages, before or after a seq, or around a message. Members, and anyone in the workspace for a public channel but those banned from it.",
		)),
		route.WithScope("chats:read"),
	)
}

// RegisterPostMessageRoute registers POST /{id}/messages.
func (r *Resources) RegisterPostMessageRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/messages", gate(r, r.HandlePostMessage),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &MessageOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Message posted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Post a chat message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Posts a message, a thread reply or a quote reply in a chat the caller is a member of, with attachments or as a voice message; the bot of an integration may put buttons under it. The client generates the message id; sending it again returns the stored message.",
		)),
		route.WithScope("chats:write"),
	)
}

// RegisterPatchMessageRoute registers PATCH /{id}/messages/{message_id}.
func (r *Resources) RegisterPatchMessageRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/messages/{message_id}", gate(r, r.HandlePatchMessage),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &MessageOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Message edited")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Edit a chat message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes the text of the caller's own message, or the buttons of a bot's; the previous version is kept in its edit history",
		)),
		route.WithScope("chats:write"),
	)
}

// RegisterDeleteMessageRoute registers DELETE /{id}/messages/{message_id}.
func (r *Resources) RegisterDeleteMessageRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{id}/messages/{message_id}",
		gate(r, r.HandleDeleteMessage),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Message deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a chat message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Leaves a tombstone in place of a message: authors delete their own, channel admins and workspace admins any. The content stays readable by workspace admins.",
		)),
		route.WithScope("chats:write"),
	)
}

// RegisterGetThreadRoute registers GET /{id}/messages/{message_id}/thread.
func (r *Resources) RegisterGetThreadRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/messages/{message_id}/thread", gate(r, r.HandleGetThread),
		route.WithResponse(http.StatusOK, &ThreadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Thread")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a thread")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns a message and the replies of its thread after a seq, oldest first. Members, and anyone in the workspace for a public channel but those banned from it.",
		)),
		route.WithScope("chats:read"),
	)
}

// RegisterGetMessageEditsRoute registers GET /{id}/messages/{message_id}/edits.
func (r *Resources) RegisterGetMessageEditsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/messages/{message_id}/edits", gate(r, r.HandleGetMessageEdits),
		route.WithResponse(
			http.StatusOK,
			&MessageHistoryOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Message and its previous versions"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a message's edit history")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the previous versions of a message, to its author, the chat's admins and workspace admins. Only workspace admins read deleted messages, with their content. Workspace admins' reads are recorded in the admin log.",
		)),
		route.WithScope("chats:read"),
	)
}
