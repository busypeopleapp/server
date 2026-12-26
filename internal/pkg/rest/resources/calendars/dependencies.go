package calendars

import (
	"context"
	"time"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// Apps gives the outputs of the AI apps content was written with.
type Apps interface {
	Outputs(ctx context.Context, marks ...*viaapp.Mark) []*viaapprest.ViaAppOutput
}

// Calendars is what the calendar routes need from the calendars.
type Calendars interface {
	Calendars(ctx context.Context, workspace types.IDV7, actor module.Actor) ([]module.Calendar, error)
	MemberCalendars(ctx context.Context, workspace, owner types.IDV7, actor module.Actor) ([]module.Calendar, error)
	Calendar(ctx context.Context, workspace, id types.IDV7, actor module.Actor) (module.Calendar, error)
	CreateCalendar(
		ctx context.Context,
		workspace types.IDV7,
		params module.CalendarParams,
		actor module.Actor,
	) (module.Calendar, error)
	UpdateCalendar(
		ctx context.Context,
		workspace, id types.IDV7,
		params module.UpdateCalendarParams,
		actor module.Actor,
	) (module.Calendar, error)
	DeleteCalendar(ctx context.Context, workspace, id types.IDV7, actor module.Actor) error
	SetPrefs(
		ctx context.Context,
		workspace, id types.IDV7,
		hidden bool,
		color string,
		actor module.Actor,
	) (module.Calendar, error)
	RemovePrefs(ctx context.Context, workspace, id types.IDV7, actor module.Actor) error
	Event(ctx context.Context, workspace, id types.IDV7, actor module.Actor) (module.Event, error)
	Events(
		ctx context.Context,
		workspace, calendar types.IDV7,
		from, to time.Time,
		actor module.Actor,
	) ([]module.Occurrence, error)
	CreateEvent(
		ctx context.Context,
		workspace, calendar types.IDV7,
		params module.EventParams,
		actor module.Actor,
	) (module.Event, error)
	UpdateEvent(
		ctx context.Context,
		workspace, id types.IDV7,
		scope module.Scope,
		occurrence *time.Time,
		params module.UpdateEventParams,
		actor module.Actor,
	) (module.Event, error)
	DeleteEvent(
		ctx context.Context,
		workspace, id types.IDV7,
		scope module.Scope,
		occurrence *time.Time,
		actor module.Actor,
	) error
	EventCall(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		actor module.Actor,
	) (module.EventCall, error)
	StartCall(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		kind repository.ChatCallKind,
		device string,
		actor module.Actor,
	) (chats.CallAccess, error)
	JoinCall(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		device string,
		actor module.Actor,
	) (chats.CallAccess, error)
	LeaveCall(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		device string,
		actor module.Actor,
	) error
	EndCall(ctx context.Context, workspace, id types.IDV7, occurrence *time.Time, actor module.Actor) error
	InviteBot(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		params chats.InviteBotParams,
		actor module.Actor,
	) (chats.BotInvitation, error)
	RemoveBot(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		bot types.IDV7,
		actor module.Actor,
	) error
	CallConsents(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		locale repository.Locale,
		actor module.Actor,
	) ([]chats.CallConsent, error)
	AnswerCallBot(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		bot types.IDV7,
		answer repository.ChatCallBotAnswer,
		locale repository.Locale,
		actor module.Actor,
	) (chats.CallConsent, error)
	Answer(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		answer repository.CalendarAnswer,
		comment string,
		actor module.Actor,
	) (module.Event, error)
	RemoveInvitation(ctx context.Context, workspace, id types.IDV7, actor module.Actor) error
	NextFree(
		ctx context.Context,
		workspace, member types.IDV7,
		minutes *int,
		from *time.Time,
		actor module.Actor,
	) (module.FreeSlot, error)
	Stats(
		ctx context.Context,
		workspace types.IDV7,
		period module.Period,
		start time.Time,
		timeZone string,
		actor module.Actor,
	) (module.PeriodStats, error)
	ProjectEvents(
		ctx context.Context,
		workspace, project types.IDV7,
		from, to time.Time,
		actor module.Actor,
	) ([]module.ProjectItem, error)
	CreateFeed(
		ctx context.Context,
		workspace types.IDV7,
		target module.FeedTarget,
		actor module.Actor,
	) (module.Feed, string, error)
	Feed(ctx context.Context, workspace types.IDV7, target module.FeedTarget, actor module.Actor) (module.Feed, error)
	DeleteFeed(ctx context.Context, workspace types.IDV7, target module.FeedTarget, actor module.Actor) error
	FeedContent(ctx context.Context, token string) ([]byte, error)
	CreateAppPassword(
		ctx context.Context,
		workspace types.IDV7,
		name string,
		actor module.Actor,
	) (module.AppPassword, string, error)
	AppPasswords(ctx context.Context, workspace types.IDV7, actor module.Actor) ([]module.AppPassword, error)
	DeleteAppPassword(ctx context.Context, workspace, id types.IDV7, actor module.Actor) error
	SharedCalendars(
		ctx context.Context,
		workspace types.IDV7,
		search string,
		offset, limit int32,
		actor module.Actor,
	) ([]module.Calendar, int64, error)
	Subscribe(ctx context.Context, workspace, id types.IDV7, actor module.Actor) (module.Calendar, error)
	Invitations(
		ctx context.Context,
		workspace types.IDV7,
		from, to time.Time,
		answers []repository.CalendarAnswer,
		actor module.Actor,
	) ([]module.Occurrence, error)
}
