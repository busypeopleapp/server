package documents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// Embed kinds [Resources.HandleResolve] answers.
const (
	KindMessage = "message"
	KindEvent   = "event"
	KindFile    = "file"
)

// EventKey is the key of an event in [ResolveOutput.Events]: its id, then,
// for an occurrence of a series, a slash and the occurrence's original
// start in RFC 3339, at UTC.
func EventKey(id types.IDV7, occurrence *time.Time) string {
	if occurrence == nil {
		return id.String()
	}
	return id.String() + "/" + occurrence.UTC().Format(time.RFC3339)
}

// messages resolves quoted messages: the caller reads their chat.
func (res *resolver) messages(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	if len(ids) == 0 {
		return nil
	}
	viewer, err := res.getViewer(ctx)
	if err != nil {
		return err
	}
	actor := chats.Actor{User: viewer.User, WorkspaceAdmin: viewer.Admin, Bot: auth.IsIntegration(ctx)}
	for _, id := range ids {
		if res.lacks(ctx, "chats:read") {
			out.Messages[id.String()] = ResolvedMessage{Restricted: true}
			continue
		}
		msg, c, errQuote := res.r.chats.Quote(ctx, res.in.WorkspaceID, id, actor)
		switch {
		case errors.Is(errQuote, chats.ErrNoSuchMessage):
			out.Messages[id.String()] = ResolvedMessage{Deleted: true}
		case errors.Is(errQuote, chats.ErrNoSuchChat), errors.Is(errQuote, chats.ErrNotMember),
			errors.Is(errQuote, chats.ErrBanned), errors.Is(errQuote, chats.ErrPrivateUnavailable),
			errors.Is(errQuote, chats.ErrDisabled):
			out.Messages[id.String()] = ResolvedMessage{Restricted: true}
		case errQuote != nil:
			return fmt.Errorf("failed to quote message: %w", errQuote)
		case msg.DeletedAt != nil:
			out.Messages[id.String()] = ResolvedMessage{Deleted: true}
		case c.Visibility == repository.ChatVisibilityPrivate || len(msg.Ciphertext) > 0:
			// Saved before documents refused them: shown as unavailable.
			out.Messages[id.String()] = ResolvedMessage{Private: true}
		default:
			out.Messages[id.String()] = getResolvedMessage(msg, c)
		}
	}
	return nil
}

// events resolves event cards: what the caller sees of them.
func (res *resolver) events(ctx context.Context, refs []ReferenceInput, out *ResolveOutput) error {
	if len(refs) == 0 {
		return nil
	}
	viewer, err := res.getViewer(ctx)
	if err != nil {
		return err
	}
	actor := calendars.Actor{User: viewer.User, WorkspaceAdmin: viewer.Admin}
	for _, ref := range refs {
		key := EventKey(ref.ID, ref.Occurrence)
		if _, done := out.Events[key]; done {
			continue
		}
		if res.lacks(ctx, "calendars:read") {
			out.Events[key] = ResolvedEvent{Restricted: true}
			continue
		}
		card, errCard := res.r.calendars.Card(ctx, res.in.WorkspaceID, ref.ID, ref.Occurrence, actor)
		switch {
		case errors.Is(errCard, calendars.ErrNoSuchEvent), errors.Is(errCard, calendars.ErrNoSuchCalendar),
			errors.Is(errCard, calendars.ErrInvalidOccurrence):
			out.Events[key] = ResolvedEvent{Deleted: true}
		case errors.Is(errCard, calendars.ErrDisabled):
			out.Events[key] = ResolvedEvent{Restricted: true}
		case errCard != nil:
			return fmt.Errorf("failed to read event: %w", errCard)
		case card.Hidden:
			out.Events[key] = ResolvedEvent{Restricted: true}
		default:
			out.Events[key] = getResolvedEvent(card)
		}
	}
	return nil
}

// files resolves files, with the rules of the files routes: a chat file
// follows its chat, a call background its own rules, any other file of the
// workspace is read by its members.
func (res *resolver) files(ctx context.Context, ids []types.IDV7, out *ResolveOutput) error {
	for _, id := range ids {
		f, err := res.r.files.Get(ctx, id)
		if errors.Is(err, files.ErrNoSuchFile) || (err == nil && !f.Workspace().Equal(res.in.WorkspaceID)) {
			out.Files[id.String()] = ResolvedFile{Deleted: true}
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to get file: %w", err)
		}
		readable, err := res.fileReadable(ctx, f)
		if err != nil {
			return err
		}
		if !readable {
			out.Files[id.String()] = ResolvedFile{Restricted: true}
			continue
		}
		variants, err := res.r.files.GetVariants(ctx, f.ID())
		if err != nil {
			return fmt.Errorf("failed to list file variants: %w", err)
		}
		out.Files[id.String()] = getResolvedFile(f, variants)
	}
	return nil
}

// fileReadable tells whether the caller reads a file of the workspace.
func (res *resolver) fileReadable(ctx context.Context, f *files.File) (bool, error) {
	// An integration reads a file with the scope of the files routes.
	if auth.IsIntegration(ctx) {
		switch {
		case f.Background():
			return false, nil
		case f.Chat().Valid:
			if res.lacks(ctx, "chats:read") {
				return false, nil
			}
		case !f.ProfilePicture() && !f.Emoji() && res.lacks(ctx, "files:read"):
			return false, nil
		}
	}
	if !f.Chat().Valid && !f.Background() {
		return true, nil
	}
	viewer, err := res.getViewer(ctx)
	if err != nil {
		return false, err
	}
	actor := chats.Actor{User: viewer.User, WorkspaceAdmin: viewer.Admin, Bot: auth.IsIntegration(ctx)}
	var uploader *types.IDV7
	if up := f.Uploader(); up.Valid {
		uploader = &up.IDV7
	}
	if f.Chat().Valid {
		cf := chats.ChatFile{
			Workspace: f.Workspace(), Chat: f.Chat().IDV7, Uploader: uploader, Removed: f.Removed(),
		}
		if msg := f.ChatMessage(); msg.Valid {
			cf.Message = &msg.IDV7
		}
		err = res.r.chats.CheckFileAccess(ctx, cf, actor)
	} else {
		err = res.r.chats.CheckBackgroundFileAccess(ctx, f.Workspace(), f.ID(), uploader, actor)
	}
	switch {
	case errors.Is(err, chats.ErrNoSuchFile), errors.Is(err, chats.ErrDisabled):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("failed to check file access: %w", err)
	}
	return true, nil
}

// getResolvedMessage maps a quoted message.
func getResolvedMessage(msg chats.Message, c chats.ChatWithMember) ResolvedMessage {
	out := ResolvedMessage{
		Chat: ResolvedChat{
			ID:         c.ID,
			Kind:       string(c.Kind),
			Visibility: string(c.Visibility),
			Name:       c.Name,
			Peer:       types.NewNullIDV7FromIDV7(c.Peer),
		},
		Author:     types.NewNullIDV7FromIDV7(msg.Author),
		Kind:       string(msg.Kind),
		CreatedAt:  msg.CreatedAt,
		EditedAt:   msg.EditedAt,
		ThreadRoot: types.NewNullIDV7FromIDV7(msg.ThreadRoot),
		Body:       msg.Body,
	}
	return out
}

// getResolvedEvent maps an event card.
func getResolvedEvent(card calendars.Card) ResolvedEvent {
	e := card.Event
	out := ResolvedEvent{
		Busy:      card.BusyOnly,
		Cancelled: card.Cancelled,
		Calendar:  types.NewNullIDV7FromIDV7(&e.Calendar),
		Start:     card.Start,
		End:       card.End,
		TimeZone:  e.TimeZone,
		AllDay:    e.AllDay,
	}
	if !card.BusyOnly {
		out.Title, out.Location = e.Title, e.Location
		out.Organizer = types.NewNullIDV7FromIDV7(e.CreatedBy)
		out.Recurring = e.Recurrence != "" || e.Parent != nil
	}
	return out
}

// getResolvedFile maps a file and its renditions.
func getResolvedFile(f *files.File, variants []*files.Variant) ResolvedFile {
	size := f.SizeBytes()
	if !f.IsReady() {
		size = f.DeclaredBytes()
	}
	out := ResolvedFile{
		Name:     f.Name(),
		MimeType: f.MimeType(),
		Status:   string(f.Status()),
		Size:     numbers.Unsigned[uint64](size),
		Variants: slicesteroid.Map(variants, func(v *files.Variant) ResolvedVariant {
			return ResolvedVariant{
				Kind:     string(v.Kind()),
				Width:    numbers.Unsigned[uint32](v.Width()),
				Height:   numbers.Unsigned[uint32](v.Height()),
				MimeType: v.MimeType(),
			}
		}),
	}
	if width, height, ok := f.Dimensions(); ok {
		out.Width = numbers.UnsignedPTR[uint32](&width)
		out.Height = numbers.UnsignedPTR[uint32](&height)
	}
	return out
}
