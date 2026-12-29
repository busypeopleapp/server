package integrations

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs is the subset of the admin logs handler used by integrations.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Broker is the subset of the broker used by integrations.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// CalendarEvents reads a calendar event as a bot sees it, in tx (on the
// primary): its object, and whether the bot sees it unmasked. See
// [botviews](../integrations/botviews/README.md).
type CalendarEvents interface {
	EventForBot(ctx context.Context, tx pgx.Tx, workspace, bot, id types.IDV7) (CalendarEventObject, bool, error)
}

// Pages reads a page as a bot sees it, in tx (on the primary): its
// object, and whether the bot may view it; and keeps the folder of an
// integration's pages. See [botviews](../integrations/botviews/README.md).
type Pages interface {
	SyncFolder(ctx context.Context, tx pgx.Tx, folder PagesFolder) error
	PageForBot(ctx context.Context, tx pgx.Tx, workspace, bot, id types.IDV7) (PageObject, bool, error)
}

// Fetcher reads manifests and logos from their URLs: on public addresses
// over https only, unless local (see [SettingsAllowLocal]).
type Fetcher interface {
	Fetch(ctx context.Context, url string, local bool) ([]byte, error)
	FetchAsset(ctx context.Context, url string, local bool) (oauth.Asset, error)
}

// Notifications is the subset of the notifications handler used by
// integrations.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}

// Plans is the subset of the plans handler used by integrations.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}

// Realtime is the subset of the realtime handler used by integrations:
// it checks the integrations' sockets with [Instance.CheckSocket].
type Realtime interface {
	SetIntegrationChecker(f realtime.IntegrationChecker)
}

// Settings is the subset of the settings handler used by integrations.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}

// Users is the subset of the users handler used by integrations.
type Users interface {
	Create(ctx context.Context, params users.CreateParams, withTX ...pgx.Tx) (users.User, error)
}

// WorkHours gives the time zone that applies to a member.
type WorkHours interface {
	Location(ctx context.Context, workspace types.IDV7, zone *string) (*time.Location, error)
}

// Workspaces is the subset of the workspaces handler used by
// integrations.
type Workspaces interface {
	AddBot(ctx context.Context, params workspaces.AddBotParams, tx ...pgx.Tx) error
	RenameBot(ctx context.Context, workspace, user types.IDV7, name string, tx ...pgx.Tx) error
	TouchBot(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) error
	RemoveMember(ctx context.Context, workspace, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	GetMember(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) (workspaces.WorkspaceMember, error)
	BuildLink(ctx context.Context, workspace types.NullIDV7, relativeLink string, tx ...pgx.Tx) (string, error)
}

// WebhookSender posts the webhooks, and the setups without a browser: to public addresses only, unless
// allowPrivate. It answers the status of the answer, or why there was
// none.
type WebhookSender interface {
	Send(ctx context.Context, url string, header http.Header, body []byte, reach WebhookReach) (int, error)
}

// WorkspaceSettings is the subset of the workspace settings handler used
// by integrations.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	Int(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)
	MemberLocale(ctx context.Context, workspace types.IDV7, locale string) (repository.Locale, error)
	Customized(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	SetIfUnset(
		ctx context.Context,
		tx pgx.Tx,
		workspace types.IDV7,
		key workspacesettings.Key,
		value string,
	) (string, error)
	Forget(ctx context.Context, workspace types.IDV7)
}
