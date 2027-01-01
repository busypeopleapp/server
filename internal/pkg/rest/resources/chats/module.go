// Package chats serves chats, their members and the channel directory
// over REST.
package chats

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/fx"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ResourceID is the REST resource identifier for chats.
const ResourceID = "chats"

// Module is the fx module for the chats resource.
var Module = fx.Module("rest/routes/chats",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance), new(*viaapprest.Resolver), new(*guests.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the chat handlers.
type Resources struct {
	chats  Chats
	apps   Apps
	guests Guests
	logger *zap.Logger
}

// New creates the chats resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(c Chats, apps Apps, invitations Guests, logger *zap.Logger) *Resources {
	return &Resources{
		chats:  c,
		apps:   apps,
		guests: invitations,
		logger: log.ComponentLogger(logger, "rest", "routes", "chats"),
	}
}

// registerRoutes registers the chat routes, literal paths before the
// `/{id}` wildcards.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetChatsRoute(server)
	r.RegisterGetDirectoryRoute(server)
	r.RegisterGetSyncRoute(server)
	r.RegisterGetSearchRoute(server)
	r.RegisterGetNotificationsRoute(server)
	r.RegisterPutNotificationsRoute(server)
	r.RegisterGetBackgroundsRoute(server)
	r.RegisterPostBackgroundRoute(server)
	r.RegisterPatchBackgroundRoute(server)
	r.RegisterDeleteBackgroundRoute(server)
	r.RegisterPostChatRoute(server)
	r.RegisterPostDirectRoute(server)
	r.RegisterPostTopicRoute(server)
	r.RegisterGetChatRoute(server)
	r.RegisterPatchChatRoute(server)
	r.RegisterDeleteChatRoute(server)
	r.RegisterGetMembersRoute(server)
	r.RegisterPostMembersRoute(server)
	r.RegisterPatchMemberRoute(server)
	r.RegisterDeleteMemberRoute(server)
	r.RegisterPostJoinRoute(server)
	r.RegisterPostLeaveRoute(server)
	r.RegisterPatchPrefsRoute(server)
	r.RegisterGetBansRoute(server)
	r.RegisterPutBanRoute(server)
	r.RegisterDeleteBanRoute(server)
	registerMessageRoutes(r, server)
	r.RegisterGetCallsRoute(server)
	r.RegisterGetCurrentCallRoute(server)
	r.RegisterPostCallRoute(server)
	r.RegisterPostJoinCallRoute(server)
	r.RegisterPostLeaveCallRoute(server)
	r.RegisterPostDeclineCallRoute(server)
	r.RegisterPostEndCallRoute(server)
	r.RegisterCallGuestsRoutes(server)
	r.RegisterCallBotsRoutes(server)
	r.RegisterPostCommitRoute(server)
	r.RegisterGetCommitsRoute(server)
	r.RegisterGetWelcomesRoute(server)
	r.RegisterDeleteWelcomeRoute(server)
}

// registerMessageRoutes registers the routes of a chat's messages and of
// what hangs on them: reactions, reads, events, pins and polls.
func registerMessageRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetMessagesRoute(server)
	r.RegisterPostMessageRoute(server)
	r.RegisterPatchMessageRoute(server)
	r.RegisterDeleteMessageRoute(server)
	r.RegisterPostActionRoute(server)
	r.RegisterFormRoutes(server)
	r.RegisterGetThreadRoute(server)
	r.RegisterGetMessageEditsRoute(server)
	r.RegisterPutReactionRoute(server)
	r.RegisterDeleteReactionRoute(server)
	r.RegisterPostReadRoute(server)
	r.RegisterPostThreadReadRoute(server)
	r.RegisterGetEventsRoute(server)
	r.RegisterGetPinsRoute(server)
	r.RegisterPutPinRoute(server)
	r.RegisterDeletePinRoute(server)
	r.RegisterPutVotesRoute(server)
	r.RegisterDeleteVotesRoute(server)
	r.RegisterPostClosePollRoute(server)
	r.RegisterPostPollOptionRoute(server)
}

// actor builds the domain actor from an authenticated workspace user.
func actor(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) (module.Actor, error) {
	user := in.User.ID()
	isAdmin, err := in.Workspace.IsAdmin(ctx, user)
	if err != nil {
		return module.Actor{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	return module.Actor{User: user, WorkspaceAdmin: isAdmin, Bot: in.User.Bot()}, nil
}

// userActor builds the domain actor of routes where workspace admin
// powers do not apply (read positions, catch-up), sparing the lookup.
func userActor(in workspace.AuthenticatedWorkspaceUser) module.Actor {
	return module.Actor{User: in.User.ID(), Bot: in.User.Bot()}
}

// chatError maps the chats errors to REST errors; nil for any other error.
func chatError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(e *resterrors.Error, name, message string) *resterrors.Error {
		e.FieldError(name, message)
		return e
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, module.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("chats are disabled in this workspace"))
	case errors.Is(err, workhours.ErrOutsideWorkHours):
		return resterrors.NewOutsideWorkHours()
	case errors.Is(err, module.ErrNoSuchChat):
		return resterrors.NewNotFound(loc.Get("chat does not exist"))
	case errors.Is(err, module.ErrNotMember):
		return resterrors.NewNotFound(loc.Get("not a member of this chat"))
	case errors.Is(err, module.ErrForbidden):
		return resterrors.NewForbidden(loc.Get("not allowed in this chat"))
	case errors.Is(err, module.ErrBanned):
		return resterrors.NewForbidden(loc.Get("banned from this chat"))
	case errors.Is(err, module.ErrInvalidName):
		return field(resterrors.NewInvalidRequest(), "name", loc.Get("name is missing or longer than 80 characters"))
	case errors.Is(err, module.ErrInvalidDescription):
		return field(
			resterrors.NewInvalidRequest(),
			"description",
			loc.Get("description is longer than 1024 characters"),
		)
	case errors.Is(err, module.ErrNameUsed):
		return field(resterrors.NewConflict(), "name", loc.Get("another channel already has this name"))
	case errors.Is(err, module.ErrNotWorkspaceMember):
		return resterrors.NewInvalidRequest(loc.Get("user is not a member of this workspace"))
	case errors.Is(err, module.ErrBotInPrivate):
		return resterrors.NewConflict(
			loc.Get("an integration's bot cannot be in a private (end-to-end encrypted) chat"),
		)
	case errors.Is(err, module.ErrGroupSize):
		return resterrors.NewInvalidRequest(
			loc.Get("a group needs at least 3 people and no more than the workspace allows"),
		)
	case errors.Is(err, module.ErrDefaultChannel):
		return resterrors.NewConflict(
			loc.Get("the default channel cannot be left, hidden, archived, made closed or private, nor deleted"),
		)
	case errors.Is(err, module.ErrLastAdmin):
		return resterrors.NewConflict(loc.Get("the last admin of a channel must name another admin first"))
	case errors.Is(err, module.ErrBotOnlySends):
		return resterrors.NewConflict(loc.Get("this bot only sends messages: you cannot write to it"))
	case errors.Is(err, module.ErrReadOnly):
		return resterrors.NewConflict(loc.Get("chat is read-only"))
	case errors.Is(err, module.ErrNotEditable):
		return resterrors.NewInvalidRequest(loc.Get("this kind of chat does not allow this change"))
	case errors.Is(err, module.ErrPrivateUnavailable):
		return resterrors.NewForbidden(loc.Get("this workspace does not allow private chats"))
	case errors.Is(err, module.ErrInvalidVisibility):
		return field(resterrors.NewInvalidRequest(), "visibility", loc.Get("this visibility is not allowed"))
	case errors.Is(err, module.ErrNoSuchTask):
		return resterrors.NewNotFound(loc.Get("task does not exist"))
	}
	return messageError(ctx, err)
}

// messageError maps the message errors to REST errors; nil for any other
// error.
func messageError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(e *resterrors.Error, name, message string) *resterrors.Error {
		e.FieldError(name, message)
		return e
	}
	// The details are for the developers of bots, like those of a manifest.
	if invalid, ok := errors.AsType[*module.InvalidActionsError](err); ok {
		return resterrors.NewInvalidRequest(invalid.Problems...)
	}
	switch {
	case errors.Is(err, module.ErrNoSuchMessage):
		return resterrors.NewNotFound(loc.Get("message does not exist"))
	case errors.Is(err, module.ErrInvalidMessageID):
		return field(
			resterrors.NewInvalidRequest(),
			"id",
			loc.Get("must be a UUIDv7 generated less than 5 minutes ago"),
		)
	case errors.Is(err, module.ErrMessageIDUsed):
		return field(resterrors.NewConflict(), "id", loc.Get("another message has this identifier"))
	case errors.Is(err, module.ErrEmptyMessage):
		return field(resterrors.NewInvalidRequest(), "body", loc.Get("message is empty"))
	case errors.Is(err, module.ErrMessageTooLong):
		return field(resterrors.NewInvalidRequest(), "body", loc.Get("message is longer than the workspace allows"))
	case errors.Is(err, module.ErrInvalidThread):
		return field(
			resterrors.NewInvalidRequest(),
			"thread_root",
			loc.Get("this message cannot have a thread"),
		)
	case errors.Is(err, module.ErrInvalidReplyTo):
		return field(resterrors.NewInvalidRequest(), "reply_to", loc.Get("quoted message is not in this chat"))
	case errors.Is(err, module.ErrActionsNotAllowed):
		return field(resterrors.NewInvalidRequest(), "actions", loc.Get("only bots put buttons on their messages"))
	case errors.Is(err, module.ErrDimmedNotAllowed):
		return field(
			resterrors.NewInvalidRequest(),
			"dimmed",
			loc.Get("only bots dim their messages, and not their polls"),
		)
	case errors.Is(err, module.ErrNoSuchAction):
		return resterrors.NewNotFound(loc.Get("this message has no such button"))
	case errors.Is(err, module.ErrActionOver):
		return resterrors.NewButtonOver(loc.Get("this button can no longer be used"))
	case errors.Is(err, module.ErrActionUnheard):
		return resterrors.NewBotUnavailable(loc.Get("this bot does not answer right now"))
	case errors.Is(err, module.ErrMessageDeleted):
		return resterrors.NewConflict(loc.Get("message is deleted"))
	case errors.Is(err, module.ErrQuota):
		return resterrors.NewPlanQuota(loc.Get("the workspace reached its message quota"))
	}
	if restErr := fileError(ctx, err); restErr != nil {
		return restErr
	}
	if restErr := formError(ctx, err); restErr != nil {
		return restErr
	}
	return stateError(ctx, err)
}

// fileError maps the attachment errors to REST errors; nil for any other
// error.
func fileError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(name, message string) *resterrors.Error {
		e := resterrors.NewInvalidRequest()
		e.FieldError(name, message)
		return e
	}
	if invalid, ok := errors.AsType[*module.InvalidFilesError](err); ok {
		return field("files", loc.Get("attach ready files you registered for this chat and never attached")).
			WithInvalidFiles(slicesteroid.Map(invalid.Files, types.IDV7.String))
	}
	if tooMany, ok := errors.AsType[*module.TooManyFilesError](err); ok {
		return field("files", loc.Get("more attachments than the workspace allows")).WithMaxFiles(tooMany.Max)
	}
	switch {
	case errors.Is(err, module.ErrFilesFixed):
		return field("files", loc.Get("the files of a voice message or an encrypted one cannot be changed"))
	case errors.Is(err, module.ErrInvalidFile):
		return field("files", loc.Get("attach ready files you registered for this chat and never attached"))
	case errors.Is(err, module.ErrTooManyFiles):
		return field("files", loc.Get("more attachments than the workspace allows"))
	case errors.Is(err, module.ErrInvalidPoll):
		return field(
			"poll",
			loc.Get(
				"a poll has 2 to 20 different options of up to 200 characters, no attachments, and closes in the future",
			),
		)
	case errors.Is(err, module.ErrInvalidVoice):
		return field(
			"voice",
			loc.Get("a voice message is one audio file of up to 15 minutes, no larger than its duration allows"),
		)
	}
	return nil
}

// formError maps the errors of the forms of bots to REST errors; nil for any
// other error.
func formError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	if invalid, ok := errors.AsType[*module.InvalidFormError](err); ok {
		return resterrors.NewInvalidRequest(invalid.Problems...)
	}
	// The rules by their names: the apps have a text for each.
	if broken, ok := errors.AsType[*module.BrokenRulesError](err); ok {
		e := resterrors.NewInvalidRequest()
		for input, rules := range broken.Fields {
			for _, rule := range rules {
				e.FieldError(input, string(rule))
			}
		}
		return e
	}
	switch {
	case errors.Is(err, module.ErrNoSuchForm):
		return resterrors.NewNotFound(loc.Get("form does not exist"))
	case errors.Is(err, module.ErrFormOver):
		return resterrors.NewFormOver(loc.Get("this form is over"))
	case errors.Is(err, module.ErrFormWaiting):
		return resterrors.NewConflict(loc.Get("this form is waiting for an answer"))
	case errors.Is(err, module.ErrFormSubmission):
		return resterrors.NewConflict(loc.Get("this form was sent from elsewhere meanwhile"))
	case errors.Is(err, module.ErrFormAnswered):
		return resterrors.NewConflict(loc.Get("this submission was answered, or is not the last one"))
	case errors.Is(err, module.ErrPeopleOnly):
		return resterrors.NewForbidden(loc.Get("only a person can use this button, not an app"))
	case errors.Is(err, module.ErrFormValues):
		return resterrors.NewInvalidRequest(loc.Get("give the values of the form by input, up to 256 KiB"))
	case errors.Is(err, module.ErrNoSuchFormButton):
		return resterrors.NewInvalidRequest(loc.Get("this form shows no such button"))
	}
	return nil
}

// stateError maps the reaction, read and catch-up errors to REST errors;
// nil for any other error.
func stateError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrInvalidEmoji):
		e := resterrors.NewInvalidRequest()
		e.FieldError("emoji", loc.Get("must be one emoji, or :shortcode: of a custom emoji of the workspace"))
		return e
	case errors.Is(err, module.ErrTooManyReactions):
		return resterrors.NewConflict(loc.Get("this message already has 50 different reactions"))
	case errors.Is(err, module.ErrNotFollowing):
		return resterrors.NewNotFound(loc.Get("not following this thread"))
	case errors.Is(err, module.ErrInvalidQuery):
		e := resterrors.NewInvalidRequest()
		e.FieldError("q", loc.Get("search for at least one word"))
		return e
	case errors.Is(err, module.ErrTooManyPins):
		return resterrors.NewConflict(loc.Get("this chat already has 100 pinned messages"))
	case errors.Is(err, module.ErrInvalidEmailMode):
		e := resterrors.NewInvalidRequest()
		e.FieldError("email", loc.Get("choose batched, daily or off"))
		return e
	case errors.Is(err, module.ErrNoSuchCall):
		return resterrors.NewNotFound(loc.Get("call does not exist"))
	case errors.Is(err, module.ErrCallEnded):
		return resterrors.NewConflict(loc.Get("this call has ended"))
	case errors.Is(err, module.ErrNotCallStarter):
		return resterrors.NewForbidden(loc.Get("only who started the call invites guests to it"))
	case errors.Is(err, module.ErrNotPublicChannel):
		return resterrors.NewForbidden(loc.Get("guests join the calls of public channels only"))
	case errors.Is(err, module.ErrCallQuota):
		return resterrors.NewPlanQuota(loc.Get("the workspace used up its call hours for this month"))
	case errors.Is(err, module.ErrCallFull):
		return resterrors.NewConflict(loc.Get("this call already has as many people as the workspace allows"))
	case errors.Is(err, module.ErrNoMediaServer):
		return resterrors.NewNoMediaServer()
	case errors.Is(err, module.ErrInvalidDevice):
		e := resterrors.NewInvalidRequest()
		e.FieldError("device", loc.Get("give a device identifier of up to 64 characters"))
		return e
	case errors.Is(err, module.ErrInvalidCallKind):
		e := resterrors.NewInvalidRequest()
		e.FieldError("kind", loc.Get("choose audio or video"))
		return e
	case errors.Is(err, module.ErrEventsExpired):
		return resterrors.NewGone(loc.Get("these changes are no longer kept; reload the latest messages"))
	}
	if restErr := backgroundError(ctx, err); restErr != nil {
		return restErr
	}
	return pollError(ctx, err)
}

// backgroundError maps the call background errors to REST errors; nil for
// any other error.
func backgroundError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrBackgroundsDisabled):
		return resterrors.NewForbidden(loc.Get("this workspace does not allow custom backgrounds"))
	case errors.Is(err, module.ErrNoSuchBackground):
		return resterrors.NewNotFound(loc.Get("background does not exist"))
	case errors.Is(err, module.ErrInvalidBackground):
		e := resterrors.NewInvalidRequest()
		e.FieldError(
			"file",
			loc.Get("give a JPEG, PNG or WebP image of up to 10 MB you registered as a background and uploaded"),
		)
		return e
	case errors.Is(err, module.ErrTooManyBackgrounds):
		return resterrors.NewConflict(loc.Get("you already have 5 backgrounds; delete one first"))
	case errors.Is(err, module.ErrTooManySharedBackgrounds):
		return resterrors.NewConflict(
			loc.Get("you already share 3 backgrounds, or the workspace shares 50; stop sharing one first"),
		)
	}
	return nil
}

// pollError maps the poll errors to REST errors, then the private chats
// ones; nil for any other error.
func pollError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrPollClosed):
		return resterrors.NewConflict(loc.Get("this poll is closed"))
	case errors.Is(err, module.ErrNotPoll):
		return resterrors.NewInvalidRequest(loc.Get("this message is not a poll"))
	case errors.Is(err, module.ErrFixedOptions):
		return resterrors.NewForbidden(loc.Get("this poll does not take new options"))
	case errors.Is(err, module.ErrInvalidPollOption):
		e := resterrors.NewInvalidRequest()
		e.FieldError(
			"text",
			loc.Get("add a new option of up to 200 characters, to a poll with fewer than 20"),
		)
		return e
	case errors.Is(err, module.ErrInvalidVote):
		e := resterrors.NewInvalidRequest()
		e.FieldError("options", loc.Get("choose existing options, only one unless the poll allows several"))
		return e
	}
	return privateError(ctx, err)
}

// privateError maps the private chat errors to REST errors; nil for any
// other error.
func privateError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(e *resterrors.Error, name, message string) *resterrors.Error {
		e.FieldError(name, message)
		return e
	}
	switch {
	case errors.Is(err, module.ErrEncryptedOnly):
		return resterrors.NewInvalidRequest(
			loc.Get(
				"private chats only take encrypted messages and encrypted files, without reactions, voice metadata or polls",
			),
		)
	case errors.Is(err, module.ErrNotPrivate):
		return resterrors.NewInvalidRequest(loc.Get("this is not a private chat"))
	case errors.Is(err, module.ErrInvalidCiphertext):
		return field(
			resterrors.NewInvalidRequest(),
			"ciphertext",
			loc.Get("give a ciphertext of up to 64 KiB, its epoch and its generation"),
		)
	case errors.Is(err, module.ErrInvalidEpoch):
		return field(resterrors.NewInvalidRequest(), "epoch", loc.Get("this epoch is ahead of the chat's group"))
	case errors.Is(err, module.ErrNoIdentity):
		return resterrors.NewConflict(loc.Get("set up end-to-end encryption before creating a private chat"))
	case errors.Is(err, module.ErrEpochConflict):
		return field(
			resterrors.NewConflict(),
			"epoch",
			loc.Get("another commit came first; fetch it and try again"),
		)
	case errors.Is(err, module.ErrGenerationConflict):
		return field(
			resterrors.NewConflict(),
			"generation",
			loc.Get("the chat's encryption group restarted; join its new generation and try again"),
		)
	case errors.Is(err, module.ErrInvalidMLSMessage):
		return resterrors.NewInvalidRequest(
			loc.Get("give a commit and welcomes of up to 1 MiB each, 500 welcomes at most"),
		)
	case errors.Is(err, module.ErrInvalidMLSDevice):
		return field(
			resterrors.NewInvalidRequest(),
			"device",
			loc.Get("give an active device of yours, and welcomes only for devices of the chat's members"),
		)
	case errors.Is(err, module.ErrNoSuchWelcome):
		return resterrors.NewNotFound(loc.Get("welcome does not exist"))
	}
	return nil
}

// handleErr returns the REST error of a domain error, or wraps an unknown
// one.
func handleErr(ctx context.Context, err error, what string) error {
	if restErr := chatError(ctx, err); restErr != nil {
		return restErr
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}
