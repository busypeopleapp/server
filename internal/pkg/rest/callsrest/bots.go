package callsrest

import (
	"context"
	"errors"
	"time"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// CallBotOutput is an integration's bot invited to a call, or in it.
type CallBotOutput struct {
	ID          types.IDV7            `json:"id"                   validate:"required"                                      description:"This presence of the bot in the call: the same after a lost connection, a new one when it is removed then invited again"`
	User        types.IDV7            `json:"user"                 validate:"required"                                      description:"The bot, a member of the workspace"`
	Integration types.IDV7            `json:"integration"          validate:"required"                                      description:"Its integration"`
	Name        string                `json:"name"                 validate:"required"                                      description:"Name of the integration"`
	LogoURL     string                `json:"logo_url,omitempty"                                                            description:"Logo of the integration; absent without one"`
	State       string                `json:"state"                validate:"required,oneof=invited listening disconnected" description:"invited (it has not joined yet), listening (it is connected, even if it hears nobody) or disconnected (it lost its connection, and may come back)"`
	InvitedBy   *CallBotInviterOutput `json:"invited_by,omitempty"                                                          description:"Who invited it; absent when they no longer exist"`
	InvitedAt   time.Time             `json:"invited_at"           validate:"required"`
	ExpiresAt   *time.Time            `json:"expires_at,omitempty"                                                          description:"When its invitation ends, while it is invited"`
	JoinedAt    *time.Time            `json:"joined_at,omitempty"                                                           description:"When it joined for the first time"`
}

// CallBotInviterOutput is who invited a bot.
type CallBotInviterOutput struct {
	User types.IDV7 `json:"user" validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// BotInvitationOutput is a bot just invited to a call.
type BotInvitationOutput struct {
	Call          CallOutput    `json:"call"           validate:"required" description:"The call"`
	Bot           CallBotOutput `json:"bot"            validate:"required" description:"The bot, invited"`
	ProjectHidden bool          `json:"project_hidden"                     description:"The bot does not see the project of the invitation, which it is not told of"`
}

// ConsentsOutput is what the caller answered to the bots of a call.
type ConsentsOutput struct {
	List []ConsentOutput `json:"list" validate:"required" description:"One for each bot that joined; none for a bot only invited"`
}

// ConsentOutput is whether the caller lets a bot get their audio, and what
// they decide on.
type ConsentOutput struct {
	Bot          types.IDV7          `json:"bot"                   validate:"required"                         description:"The id of the bot in the call's bots"`
	Reason       ConsentReasonOutput `json:"reason"                validate:"required"                         description:"Why the bot joined, in its own words"`
	PrivacyURL   ConsentLinkOutput   `json:"privacy_url"           validate:"required"                         description:"The bot's privacy terms"`
	Answer       *string             `json:"answer"                validate:"omitempty,oneof=accepted refused" description:"The caller's own answer: accepted or refused; null before any. The bot gets no audio of theirs until they accept"`
	AnswerNumber int64               `json:"answer_number"                                                     description:"Number of the caller's last answer to this bot, to give with refuse_audio; 0 before any"`
	AnsweredAt   *time.Time          `json:"answered_at,omitempty"`
	Heard        []HeardPersonOutput `json:"heard"                 validate:"required"                         description:"The people in the call now whose audio the bot gets, the caller included. The others are not told apart: they refused, or did not answer"`
}

// ConsentReasonOutput is why a bot joined a call.
type ConsentReasonOutput struct {
	Text   string `json:"text"   validate:"required" description:"Plain text"`
	Locale string `json:"locale" validate:"required" description:"The language it is in: the request's (X-BusyPeople-Locale), else en_US"`
}

// ConsentLinkOutput is the link to the privacy terms of a bot.
type ConsentLinkOutput struct {
	URL    string `json:"url"    validate:"required" description:"An https address"`
	Locale string `json:"locale" validate:"required" description:"The language it is for: the request's (X-BusyPeople-Locale), else en_US"`
}

// HeardPersonOutput is someone whose audio a bot gets.
type HeardPersonOutput struct {
	User     types.IDV7 `json:"user"     validate:"required" description:"The person: a member, or a guest when external"`
	External bool       `json:"external"                     description:"A guest, from outside the workspace"`
}

// NewBotInvitationOutput is a bot just invited, for the API.
func NewBotInvitationOutput(i chats.BotInvitation) BotInvitationOutput {
	return BotInvitationOutput{
		Call:          NewCallOutput(i.Call),
		Bot:           newCallBotOutput(i.Bot),
		ProjectHidden: i.ProjectHidden,
	}
}

// NewConsentsOutput is the consents of a call, for the API.
func NewConsentsOutput(list []chats.CallConsent) ConsentsOutput {
	return ConsentsOutput{List: slicesteroid.Map(list, NewConsentOutput)}
}

// NewConsentOutput is a consent, for the API.
func NewConsentOutput(c chats.CallConsent) ConsentOutput {
	out := ConsentOutput{
		Bot:          c.Bot,
		Reason:       ConsentReasonOutput{Text: c.Reason, Locale: string(c.ReasonLocale)},
		PrivacyURL:   ConsentLinkOutput{URL: c.PrivacyURL, Locale: string(c.PrivacyLocale)},
		AnswerNumber: c.AnswerNumber,
		AnsweredAt:   c.AnsweredAt,
		Heard: slicesteroid.Map(c.Heard, func(p chats.HeardPerson) HeardPersonOutput {
			return HeardPersonOutput{User: p.User, External: p.External}
		}),
	}
	if c.Answer != nil {
		out.Answer = new(string(*c.Answer))
	}
	return out
}

// BotError maps the errors of inviting a bot to a call, or removing it, to
// REST errors; nil for any other error.
func BotError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, chats.ErrBotAlreadyInCall):
		return resterrors.NewBotAlreadyInCall()
	case errors.Is(err, chats.ErrBotCannotJoinCalls):
		return resterrors.NewBotCannotJoinCalls()
	case errors.Is(err, chats.ErrBotNotAllowedInCall):
		return resterrors.NewBotNotAllowedInThisCall()
	case errors.Is(err, chats.ErrNotBotManager):
		return resterrors.NewNotAllowedToManageBot()
	case errors.Is(err, chats.ErrNoSuchBot):
		return resterrors.NewNotFound(loc.Get("this bot is not in the call"))
	case errors.Is(err, projects.ErrNoSuchProject):
		return resterrors.NewNotFound(loc.Get("project does not exist"))
	}
	return nil
}

// ConsentError maps the errors of the consents of a call to REST errors; nil
// for any other error. Guests are told apart that the call ended, before.
func ConsentError(ctx context.Context, err error) *resterrors.Error {
	switch {
	case errors.Is(err, chats.ErrNotInCall):
		return resterrors.NewConsentNotInCall()
	case errors.Is(err, chats.ErrBotGone), errors.Is(err, chats.ErrCallEnded):
		return resterrors.NewConsentBotGone()
	case errors.Is(err, chats.ErrInvalidBotAnswer):
		e := resterrors.NewInvalidRequest()
		e.FieldError("answer", locale.Get(ctx).Get("answer accepted or refused"))
		return e
	}
	return nil
}

func newCallBotOutput(b chats.CallBot) CallBotOutput {
	out := CallBotOutput{
		ID: b.ID, User: b.User, Integration: b.Integration, Name: b.Name, LogoURL: b.LogoURL, State: string(b.State),
		InvitedAt: b.InvitedAt, ExpiresAt: b.ExpiresAt, JoinedAt: b.JoinedAt,
	}
	if b.InvitedBy != nil {
		out.InvitedBy = &CallBotInviterOutput{User: b.InvitedBy.User, Name: b.InvitedBy.Name}
	}
	return out
}
