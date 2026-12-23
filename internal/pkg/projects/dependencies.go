package projects

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// AdminChecker tells whether a user administers a workspace: a
// workspaces.Workspace, or [Admin] when the answer is known.
type AdminChecker interface {
	IsAdmin(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error)
}

// AdminLogs is the subset of the adminlogs handler used by the projects module.
type AdminLogs interface {
	// Create records a new admin log entry.
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Broker is the subset of the broker handler used by the projects module.
type Broker interface {
	// Publish publishes a message to the specified channel.
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// Labels manages the label categories and values of projects and their
// tasks' labels.
type Labels interface {
	Categories(ctx context.Context, scope labels.Scope, tx ...pgx.Tx) ([]labels.Category, error)
	CreateCategory(
		ctx context.Context,
		scope labels.Scope,
		params labels.CategoryParams,
		tx ...pgx.Tx,
	) (labels.Category, error)
	UpdateCategory(
		ctx context.Context,
		scope labels.Scope,
		id types.IDV7,
		update labels.CategoryUpdate,
		tx ...pgx.Tx,
	) (labels.Category, error)
	DeleteCategory(ctx context.Context, scope labels.Scope, id types.IDV7, tx ...pgx.Tx) error
	CreateValue(
		ctx context.Context,
		scope labels.Scope,
		category types.IDV7,
		params labels.ValueParams,
		tx ...pgx.Tx,
	) (labels.Value, error)
	UpdateValue(
		ctx context.Context,
		scope labels.Scope,
		id types.IDV7,
		update labels.ValueUpdate,
		tx ...pgx.Tx,
	) (labels.Value, error)
	DeleteValue(ctx context.Context, scope labels.Scope, id types.IDV7, tx ...pgx.Tx) error
	TasksLabels(ctx context.Context, tasks []types.IDV7, tx ...pgx.Tx) (map[types.IDV7][]labels.Label, error)
	ProjectsCategories(
		ctx context.Context,
		projects []types.IDV7,
		tx ...pgx.Tx,
	) (map[types.IDV7][]labels.Category, error)
	ProjectCounts(ctx context.Context, project types.IDV7, tx ...pgx.Tx) (labels.Counts, error)
	GroupCounts(ctx context.Context, group types.IDV7, projects []types.IDV7, tx ...pgx.Tx) (labels.Counts, error)
	SetTaskLabels(
		ctx context.Context,
		scope labels.Scope,
		task types.IDV7,
		values []types.IDV7,
		tx ...pgx.Tx,
	) ([]labels.Label, error)
	PlanGroupMove(
		ctx context.Context,
		project types.IDV7,
		from, to *types.IDV7,
		boards [][]types.IDV7,
		tx ...pgx.Tx,
	) (*labels.GroupMove, error)
	ApplyGroupMove(ctx context.Context, move *labels.GroupMove, tx pgx.Tx) (map[types.IDV7]types.IDV7, error)
}

// IntegrationEvents publishes the changes integrations may hear about.
type IntegrationEvents interface {
	Publish(ctx context.Context, tx pgx.Tx, c integrationevents.Change) error
}

// Live publishes the live events of projects.
type Live interface {
	Publish(ctx context.Context, tx pgx.Tx, e projectevents.Event) error
	PublishGroup(ctx context.Context, tx pgx.Tx, e projectevents.GroupEvent) error
}

// Notifications tells members the tasks assigned to them.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}

// Plans is the subset of the plans handler used by the projects module.
type Plans interface {
	// Get retrieves a quota by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plans.Plan, error)
}

// Settings is the subset of the settings handler used by the projects module.
type Settings interface {
	// GetUint16 retrieves a uint16 setting.
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}

// Workspaces is the subset of the workspaces handler used by the projects module.
type Workspaces interface {
	// Get retrieves a workspace by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	// ActiveMembersIn returns the subset of the given users that are active
	// members of the workspace.
	ActiveMembersIn(ctx context.Context, workspace types.IDV7, users []types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error)
	// MemberPicturesUsed tells whether members have profile pictures in
	// the workspace.
	MemberPicturesUsed(ctx context.Context, workspace types.IDV7) (bool, error)
}
