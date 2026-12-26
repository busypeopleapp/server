package calendars

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// IntegrationEvents publishes the changes integrations may hear about.
type IntegrationEvents interface {
	Publish(ctx context.Context, tx pgx.Tx, c integrationevents.Change) error
}

// Broker is the subset of the broker used to publish live calendar events.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// WorkspaceSettings reads whether a workspace has calendars and their
// sync, and its default free slot length.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	Int(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)
}

// Workspaces checks who may be invited, names the workspace in mails, and
// who a feed is read as.
type Workspaces interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	ActiveMembersByEmail(
		ctx context.Context,
		workspace types.IDV7,
		emails []string,
		tx ...pgx.Tx,
	) (map[string]types.IDV7, error)
	ActiveMembersIn(ctx context.Context, workspace types.IDV7, users []types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error)
	IsMember(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) (bool, error)
	IsAdmin(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) (bool, error)
}

// Users loads the attendees mails go to, the organizer they name, and a
// member's time zone.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Mailing queues the mails of invitations.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Projects reads what project calendars are built from, and a member's
// projects (CalDAV).
type Projects interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Project, error)
	ListMilestones(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]projects.Milestone, error)
	ListTasks(ctx context.Context, params projects.ListTasksParams, tx ...pgx.Tx) ([]projects.Task, int64, error)
	GetUserProjectsInWorkspace(
		ctx context.Context,
		userID, workspace types.IDV7,
		tx ...pgx.Tx,
	) ([]projects.Project, error)
}

// WorkHours refuses events outside the workspace's working hours, when it
// restricts them, and gives them to free slot searches.
type WorkHours interface {
	Get(ctx context.Context, workspace types.IDV7) (workhours.WorkHours, error)
	CheckEvent(ctx context.Context, workspace, user types.IDV7, start, end time.Time, allDay bool) error
}

// Notifications notifies the invited members and the organizers of their
// answers, and reads those notifications in emails.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}

// Chats runs the calls of events, which share those of chats: their
// records, their size, the workspace's call hours and the media server.
type Chats interface {
	EventCalls(ctx context.Context, workspace, event types.IDV7) ([]chats.Call, error)
	StartEventCall(
		ctx context.Context,
		t chats.EventTarget,
		kind repository.ChatCallKind,
		device string,
		user types.IDV7,
	) (chats.CallAccess, error)
	JoinEventCall(ctx context.Context, t chats.EventTarget, device string, user types.IDV7) (chats.CallAccess, error)
	LeaveEventCall(ctx context.Context, t chats.EventTarget, device string, user types.IDV7) error
	EndEventCall(ctx context.Context, t chats.EventTarget, user types.IDV7, manager bool) error
	EndEventCalls(ctx context.Context, tx pgx.Tx, t chats.EventTarget, following bool, user types.IDV7) error
	MoveEventCalls(ctx context.Context, tx pgx.Tx, t chats.EventTarget, to types.IDV7) error
	InviteBotToEvent(
		ctx context.Context,
		t chats.EventTarget,
		params chats.InviteBotParams,
		actor chats.Actor,
		creator bool,
	) (chats.BotInvitation, error)
	RemoveBotFromEvent(
		ctx context.Context,
		t chats.EventTarget,
		bot types.IDV7,
		actor chats.Actor,
		creator bool,
	) error
	SetEventCallRights(ctx context.Context, call *chats.Call, reader types.IDV7, creator bool)
	EventCallConsents(ctx context.Context, t chats.EventTarget, reader chats.CallReader) ([]chats.CallConsent, error)
	AnswerEventCallBot(
		ctx context.Context,
		t chats.EventTarget,
		bot types.IDV7,
		answer repository.ChatCallBotAnswer,
		reader chats.CallReader,
	) (chats.CallConsent, error)
}

// CallBots tells which attendees are bots that join calls.
type CallBots interface {
	CallBots(
		ctx context.Context,
		workspace types.IDV7,
		users []types.IDV7,
		tx ...pgx.Tx,
	) (map[types.IDV7]integrations.Integration, error)
}

// Guests counts the people invited by email within the sending limits, and
// lets them in calls.
type Guests interface {
	CountInvitations(ctx context.Context, tx pgx.Tx, workspace, user types.IDV7, n int) error
	CountMails(
		ctx context.Context,
		tx pgx.Tx,
		workspace types.IDV7,
		emails []string,
		cancelled bool,
	) (map[string]bool, error)
	SetEventGuests(ctx context.Context, tx pgx.Tx, g guests.EventGuests, invite bool) (map[string]string, error)
	LinkEventGuests(
		ctx context.Context,
		tx pgx.Tx,
		workspace, event types.IDV7,
		emails []string,
	) (map[string]string, error)
}

// Plans tells why calendar sync is off: the workspace's plan does not
// include it, or its admins turned it off.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}
