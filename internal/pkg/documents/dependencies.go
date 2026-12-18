package documents

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker handler used by the documents module.
type Broker interface {
	// Publish publishes a message to the specified channel.
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	// RegisterHandler handles a message type on a channel.
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	// UnregisterHandler stops handling a message type on a channel.
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// IntegrationEvents publishes the changes integrations may hear about.
type IntegrationEvents interface {
	Publish(ctx context.Context, tx pgx.Tx, c integrationevents.Change) error
}

// Files is the subset of the files handler used by the documents module.
type Files interface {
	// Get retrieves a file by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*files.File, error)
}

// Projects is the subset of the projects handler used by the documents module.
type Projects interface {
	// Get retrieves a project by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Project, error)
	// GetTaskByDescriptionDocument retrieves the task owning the given
	// description document.
	GetTaskByDescriptionDocument(ctx context.Context, documentID types.IDV7, tx ...pgx.Tx) (projects.Task, error)
	// GetMilestoneByDescriptionDocument retrieves the milestone owning
	// the given description document.
	GetMilestoneByDescriptionDocument(
		ctx context.Context,
		documentID types.IDV7,
		tx ...pgx.Tx,
	) (projects.Milestone, error)
	// GetTask retrieves a task by its identifier.
	GetTask(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Task, error)
	// UpdateTask updates a task.
	UpdateTask(
		ctx context.Context,
		id types.IDV7,
		params projects.UpdateTaskParams,
		tx ...pgx.Tx,
	) (projects.Task, error)
	// RecordActivity records a project activity entry.
	RecordActivity(ctx context.Context, params projects.RecordActivityParams, tx ...pgx.Tx) (projects.Activity, error)
	// GetTaskStatus retrieves a task status by its identifier.
	GetTaskStatus(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.TaskStatus, error)
	// PublishLive publishes a live event of a project (a task's comments).
	PublishLive(ctx context.Context, tx pgx.Tx, project types.IDV7, eventType string, data any) error
}

// Plans is the subset of the plans handler used by the documents module.
type Plans interface {
	// Get retrieves a quota by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plans.Plan, error)
}

// Labels manages the label categories and values of a workspace's pages
// and their labels.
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
	DocumentsLabels(ctx context.Context, documents []types.IDV7, tx ...pgx.Tx) (map[types.IDV7][]labels.Label, error)
	SetDocumentLabels(
		ctx context.Context,
		scope labels.Scope,
		document types.IDV7,
		values []types.IDV7,
		tx ...pgx.Tx,
	) ([]labels.Label, error)
}

// Workspaces is the subset of the workspaces handler used by the documents module.
type Workspaces interface {
	// Get retrieves a workspace by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	// IsMember tells whether a user is an active member of a workspace.
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	// Domain is the instance's domain.
	Domain(ctx context.Context) (string, error)
}

// WorkspaceSettings reads the documents' workspace settings.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	Int(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)
	String(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (string, error)
}

// Realtime relays co-editing frames to a document's editors.
type Realtime interface {
	JoinRoom(ctx context.Context, room string, user types.IDV7) error
	LeaveRoom(ctx context.Context, room string, user types.IDV7) error
	RoomMembers(ctx context.Context, room string) ([]types.IDV7, error)
	Relay(ctx context.Context, workspace types.IDV7, users []types.IDV7, frame realtime.Frame) error
	HandleClientFrames(frameType string, h realtime.ClientFrameHandler)
	RemoveClientFrames(frameType string)
}

// Notifications notifies the members mentioned in documents.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}
