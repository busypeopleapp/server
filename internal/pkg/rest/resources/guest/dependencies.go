package guest

import (
	"context"
	"io"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
)

// Calendars reads and answers events by their answer links.
type Calendars interface {
	EventByLink(ctx context.Context, token string) (calendars.LinkedEvent, error)
	AnswerByLink(
		ctx context.Context,
		token string,
		answer repository.CalendarAnswer,
		comment string,
		revision int32,
	) (calendars.LinkedEvent, error)
}

// Guests opens the links of invitations, the sessions of guests, and the
// pages they read.
type Guests interface {
	ApprovePage(
		ctx context.Context,
		token, session string,
		version int32,
		decision documents.Decision,
		note *string,
	) (documents.Approval, error)
	Authenticate(ctx context.Context, token, session string) (guests.Link, guests.Session, error)
	Call(ctx context.Context, token, session string) (guests.Call, error)
	JoinCall(ctx context.Context, token, session, device string) (chats.CallAccess, error)
	LeaveCall(ctx context.Context, token, session, device string) error
	CallConsents(
		ctx context.Context,
		token, session string,
		locale repository.Locale,
	) ([]chats.CallConsent, error)
	AnswerCallBot(
		ctx context.Context,
		token, session string,
		bot types.IDV7,
		answer repository.ChatCallBotAnswer,
		locale repository.Locale,
	) (chats.CallConsent, error)
	Inviter(ctx context.Context, link guests.Link) string
	NewSession(ctx context.Context, token, code string, device guests.Device) (string, guests.Session, error)
	OpenLink(ctx context.Context, token string) (guests.Link, error)
	Page(ctx context.Context, token, session string) (guests.Page, error)
	PageFile(ctx context.Context, token, session string, id types.IDV7) (*files.File, io.ReadCloser, error)
	PageVersion(ctx context.Context, token, session string) (int32, error)
	SendCode(ctx context.Context, token string, l i18n.Locale) error
	SetName(ctx context.Context, token, session, name string) (guests.Session, error)
}
