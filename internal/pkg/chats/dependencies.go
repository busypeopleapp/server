package chats

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/settings"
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

// Settings is the subset of the instance settings used by chats.
type Settings interface {
	GetInt64(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (int64, error)
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	Set(ctx context.Context, category, key settings.Key, value any) error
}

// WorkspaceSettings is the subset of the workspace settings used by chats.
type WorkspaceSettings interface {
	Int(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	String(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (string, error)
}

// Workspaces is the subset of the workspaces handler used by chats.
type Workspaces interface {
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	BuildLink(ctx context.Context, workspace types.NullIDV7, relativeLink string, tx ...pgx.Tx) (string, error)
}

// Files is the subset of the files handler used for chat attachments.
type Files interface {
	Delete(ctx context.Context, id types.IDV7) error
}

// Mailing is the subset of the mailing handler used for chat emails.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Users is the subset of the users handler used for chat emails and the
// names of members.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Projects is the subset of the projects handler used by task topics, and by
// the forms of bots for the projects people choose.
type Projects interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Project, error)
	VisibleProject(
		ctx context.Context, actor projects.Actor, workspace, id types.IDV7, tx ...pgx.Tx,
	) (projects.Project, error)
	GetTask(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Task, error)
}

// Plans is the subset of the plans handler used for the message quota.
type Plans interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plans.Plan, error)
}

// CallNodes places the calls on the SFUs, and lets devices into their rooms
// and on the TURN servers.
type CallNodes interface {
	Place(ctx context.Context, tx pgx.Tx) (*types.IDV7, error)
	Access(ctx context.Context, node types.IDV7, claims roomtoken.Claims) (callnodes.RoomAccess, error)
	TakesBots(ctx context.Context, node types.IDV7) (bool, error)
	TURNServers(
		ctx context.Context, user types.IDV7, expires time.Time, others []string,
	) (callnodes.TURNAccess, error)
}

// CallBots tells the integrations behind bots, and which bots join calls.
type CallBots interface {
	Availability(ctx context.Context, workspace types.IDV7) error
	BotIntegration(ctx context.Context, workspace, bot types.IDV7, tx ...pgx.Tx) (integrations.Integration, error)
	CallBot(ctx context.Context, workspace, bot types.IDV7, tx ...pgx.Tx) (integrations.Integration, error)
	CallBots(
		ctx context.Context, workspace types.IDV7, users []types.IDV7, tx ...pgx.Tx,
	) (map[types.IDV7]integrations.Integration, error)
	LogoURL(integration types.IDV7, hash string) string
}

// Notifications tells who invited a bot to a call that it did not join.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}

// Documents reads the description of a topic's task, for the bots in its
// calls, and tells which pages a bot may open with an action.
type Documents interface {
	AccessDocumentInTx(
		ctx context.Context,
		tx pgx.Tx,
		workspace types.IDV7,
		viewer documents.Viewer,
		id types.IDV7,
		minLevel documents.Level,
	) (documents.Document, documents.Level, error)
	LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error)
	MarkdownLinks(ctx context.Context, workspace types.IDV7) (documents.LinkBase, error)
}

// Broker is the subset of the broker used by chats.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	Flush(ctx context.Context, ids ...types.IDV7)
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// Realtime is the subset of the realtime handler used to deliver chat
// events to sockets.
type Realtime interface {
	HasWorkspace(workspace types.IDV7) bool
	GetPresence(ctx context.Context, users []types.IDV7) ([]realtime.Presence, error)
	SendToUsers(workspace types.IDV7, users []types.IDV7, frame realtime.Frame)
	Relay(ctx context.Context, workspace types.IDV7, users []types.IDV7, frame realtime.Frame) error
	HandleClientFrames(frameType string, h realtime.ClientFrameHandler)
	RemoveClientFrames(frameType string)
	SetWatchChecker(f realtime.WatchChecker)
	Watchers(workspace, chat types.IDV7) []types.IDV7
	SendToWatchers(workspace, chat types.IDV7, users []types.IDV7, frame realtime.Frame)
	Unwatch(workspace, chat types.IDV7, users []types.IDV7)
}

// AdminLogs is the subset of the admin logs used by chats.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// WorkHours refuses writing in chats and calls outside the workspace's
// working hours, when it restricts them, and gives a member's time zone.
type WorkHours interface {
	Check(ctx context.Context, workspace, user types.IDV7, feature workhours.Feature) error
	Location(ctx context.Context, workspace types.IDV7, zone *string) (*time.Location, error)
}
