package mcp

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// OAuth is the subset of the authorization server used by the MCP server.
type OAuth interface {
	Authenticate(ctx context.Context, resource, token string) (oauth.Access, error)
	RequireAvailable(ctx context.Context, resource string, workspace types.IDV7) error
	RecordCall(ctx context.Context, p oauth.CallParams)
	ClientByID(ctx context.Context, id types.IDV7) (oauth.Client, error)
}

// Marks marks what tools write with the app that called them.
type Marks interface {
	Mark(client types.IDV7, name, logoHash string) viaapp.Mark
}

// Metadata gives the URL of the MCP server's protected resource metadata,
// for its `WWW-Authenticate` challenge.
type Metadata interface {
	ResourceMetadataURL(r oauth.ResourceSpec, slug string) string
}

// Settings is the subset of the settings handler used by the MCP server.
type Settings interface {
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}

// WorkspaceSettings tells whether a workspace names its members by their
// nicknames.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}

// Users is the subset of the users handler used by the MCP server.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces is the subset of the workspaces handler used by the MCP
// server.
type Workspaces interface {
	ActiveMembersByEmail(
		ctx context.Context,
		workspace types.IDV7,
		emails []string,
		tx ...pgx.Tx,
	) (map[string]types.IDV7, error)
	GetBySlug(ctx context.Context, slug string, tx ...pgx.Tx) (workspaces.Workspace, error)
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	IsAdmin(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	SearchMembers(
		ctx context.Context,
		params workspaces.SearchMembersParams,
		tx ...pgx.Tx,
	) ([]workspaces.WorkspaceMember, int64, error)
}

// Projects is the subset of the projects handler the project tools use.
type Projects interface {
	List(ctx context.Context, params projects.ListParams, tx ...pgx.Tx) ([]projects.Project, int64, error)
	VisibleProject(
		ctx context.Context,
		actor projects.Actor,
		workspace, id types.IDV7,
		tx ...pgx.Tx,
	) (projects.Project, error)
	VisibleTask(
		ctx context.Context,
		actor projects.Actor,
		workspace, id types.IDV7,
		tx ...pgx.Tx,
	) (projects.Project, projects.Task, error)
	GetTask(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Task, error)
	GetTaskByNumber(ctx context.Context, workspace types.IDV7, number int64, tx ...pgx.Tx) (projects.Task, error)
	DescribedTasks(ctx context.Context, docs []types.IDV7, tx ...pgx.Tx) (map[types.IDV7]types.IDV7, error)
	TaskFamily(ctx context.Context, t projects.Task, tx ...pgx.Tx) (projects.Task, *projects.TaskParent, error)
	CloseTaskWithSubTasks(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) (projects.Task, error)
	CompleteTaskWithSubTasks(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) (projects.Task, error)
	ListTasks(ctx context.Context, params projects.ListTasksParams, tx ...pgx.Tx) ([]projects.Task, int64, error)
	SearchTasks(
		ctx context.Context,
		actor projects.Actor,
		params projects.SearchTasksParams,
		tx ...pgx.Tx,
	) ([]projects.FoundTask, int64, error)
	ListTasksNested(
		ctx context.Context,
		params projects.ListTasksParams,
		tx ...pgx.Tx,
	) ([]projects.NestedTask, int64, error)
	ListTaskStatuses(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]projects.TaskStatus, error)
	CreateTask(ctx context.Context, params projects.CreateTaskParams, tx ...pgx.Tx) (projects.Task, error)
	UpdateTask(
		ctx context.Context,
		id types.IDV7,
		params projects.UpdateTaskParams,
		tx ...pgx.Tx,
	) (projects.Task, error)
	SetTaskCompleted(
		ctx context.Context,
		id types.IDV7,
		completed bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (projects.Task, error)
	SetTaskClosed(
		ctx context.Context,
		id types.IDV7,
		closed bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (projects.Task, error)
	SetTaskArchived(
		ctx context.Context,
		id types.IDV7,
		archived bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (projects.Task, error)
	MoveTask(ctx context.Context, params projects.MoveTaskParams, tx ...pgx.Tx) (projects.Task, error)
	CreateLabelCategory(
		ctx context.Context,
		project types.IDV7,
		params labels.CategoryParams,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (labels.Category, error)
	UpdateLabelCategory(
		ctx context.Context,
		project, id types.IDV7,
		update labels.CategoryUpdate,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (labels.Category, error)
	DeleteLabelCategory(ctx context.Context, project, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	CreateLabelValue(
		ctx context.Context,
		project, category types.IDV7,
		params labels.ValueParams,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (labels.Value, error)
	UpdateLabelValue(
		ctx context.Context,
		project, id types.IDV7,
		update labels.ValueUpdate,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (labels.Value, error)
	DeleteLabelValue(ctx context.Context, project, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	ListMilestones(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]projects.Milestone, error)
	CreateMilestone(
		ctx context.Context,
		params projects.CreateMilestoneParams,
		tx ...pgx.Tx,
	) (projects.Milestone, error)
	UpdateMilestone(
		ctx context.Context,
		id types.IDV7,
		params projects.UpdateMilestoneParams,
		tx ...pgx.Tx,
	) (projects.Milestone, error)
	SetMilestoneCompleted(
		ctx context.Context,
		id types.IDV7,
		completed bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (projects.Milestone, error)
	Update(ctx context.Context, id types.IDV7, params projects.UpdateParams, tx ...pgx.Tx) (projects.Project, error)
	GetSprint(ctx context.Context, project types.IDV7, number int32, tx ...pgx.Tx) (projects.Sprint, error)
	DeleteMilestone(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	CloseSprint(ctx context.Context, project types.IDV7, actor *types.IDV7, tx ...pgx.Tx) (projects.Sprint, error)
	ListSprints(
		ctx context.Context,
		project types.IDV7,
		params projects.ListSprintsParams,
		tx ...pgx.Tx,
	) ([]projects.Sprint, int64, error)
	SearchMembers(
		ctx context.Context,
		params projects.SearchMembersParams,
		tx ...pgx.Tx,
	) ([]projects.ProjectMember, int64, error)
	ListActivities(
		ctx context.Context,
		params projects.ListActivitiesParams,
		tx ...pgx.Tx,
	) ([]projects.Activity, int64, error)
	GetGroup(ctx context.Context, id types.IDV7, actor projects.Actor, tx ...pgx.Tx) (projects.ProjectGroup, error)
	GetGroupBySlug(
		ctx context.Context,
		workspace types.IDV7,
		slug string,
		actor projects.Actor,
		tx ...pgx.Tx,
	) (projects.ProjectGroup, error)
	ListGroups(
		ctx context.Context,
		workspace types.IDV7,
		actor projects.Actor,
		limit, offset int32,
		tx ...pgx.Tx,
	) ([]projects.ProjectGroup, int64, error)
	GroupRefs(
		ctx context.Context,
		ids []types.IDV7,
		actor projects.Actor,
		tx ...pgx.Tx,
	) (map[types.IDV7]projects.GroupRef, error)
	GroupLabelsReadable(
		ctx context.Context,
		workspace, group types.IDV7,
		actor projects.Actor,
		tx ...pgx.Tx,
	) ([]types.IDV7, error)
	MoveToGroup(
		ctx context.Context,
		project types.IDV7,
		params projects.MoveParams,
		tx ...pgx.Tx,
	) (*projects.MovePreview, error)
	CreateGroupLabelCategory(
		ctx context.Context,
		group types.IDV7,
		params labels.CategoryParams,
		tx ...pgx.Tx,
	) (labels.Category, error)
	UpdateGroupLabelCategory(
		ctx context.Context,
		group, id types.IDV7,
		update labels.CategoryUpdate,
		tx ...pgx.Tx,
	) (labels.Category, error)
	DeleteGroupLabelCategory(ctx context.Context, group, id types.IDV7, tx ...pgx.Tx) error
	CreateGroupLabelValue(
		ctx context.Context,
		group, category types.IDV7,
		params labels.ValueParams,
		tx ...pgx.Tx,
	) (labels.Value, error)
	UpdateGroupLabelValue(
		ctx context.Context,
		group, id types.IDV7,
		update labels.ValueUpdate,
		tx ...pgx.Tx,
	) (labels.Value, error)
	DeleteGroupLabelValue(ctx context.Context, group, id types.IDV7, tx ...pgx.Tx) error
}

// Labels is the subset of the labels handler the task tools use.
type Labels interface {
	Categories(ctx context.Context, scope labels.Scope, tx ...pgx.Tx) ([]labels.Category, error)
	Filter(ctx context.Context, scope labels.Scope, filter string, tx ...pgx.Tx) (*labels.Filter, error)
}

// Documents is the subset of the documents handler the document and
// reminder tools, and task descriptions, use.
type Documents interface {
	RequireEnabled(ctx context.Context, workspace types.IDV7) error
	Allowed(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) error
	Search(ctx context.Context, params documents.SearchParams) ([]documents.SearchResult, int64, error)
	List(ctx context.Context, params documents.ListParams, tx ...pgx.Tx) ([]documents.Document, int64, error)
	Children(
		ctx context.Context,
		workspace types.IDV7,
		folder types.NullIDV7,
		tx ...pgx.Tx,
	) ([]documents.Folder, []documents.TreeDocument, error)
	AccessFolder(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		folder types.NullIDV7,
		minLevel documents.Level,
	) (documents.Level, error)
	AccessDocument(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		id types.IDV7,
		minLevel documents.Level,
	) (documents.Document, documents.Level, error)
	FolderLevels(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		folders []types.IDV7,
	) (map[types.IDV7]documents.Level, error)
	DocumentLevels(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		docs []documents.Document,
	) (map[types.IDV7]documents.Level, error)
	LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error)
	PageVersion(ctx context.Context, id types.IDV7, version int32) (int32, []documents.Block, error)
	UpdatePage(ctx context.Context, params documents.UpdatePageParams) (documents.Document, int32, error)
	Move(
		ctx context.Context,
		workspace, id types.IDV7,
		folder types.NullIDV7,
		position documents.Position,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (documents.Document, error)
	Trash(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	LinkBase(ctx context.Context, workspace types.IDV7) (documents.LinkBase, error)
	Import(ctx context.Context, params documents.ImportParams) (documents.Document, error)
	CreateDescription(
		ctx context.Context,
		project types.IDV7,
		profile documents.Profile,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (documents.Document, error)
	CreateVersion(
		ctx context.Context,
		params documents.CreateVersionParams,
		tx ...pgx.Tx,
	) (documents.Version, error)
	CreateTaskThread(
		ctx context.Context,
		params documents.CreateTaskThreadParams,
		tx ...pgx.Tx,
	) (documents.Thread, error)
	TaskThreads(ctx context.Context, task types.IDV7) ([]documents.Thread, error)
	ReplyTask(
		ctx context.Context,
		workspace types.IDV7,
		task projects.Task,
		thread types.IDV7,
		body []documents.NewBlock,
		actor types.IDV7,
	) (documents.Comment, error)
	TaskComment(ctx context.Context, task projects.Task, id types.IDV7) (documents.Comment, error)
	EditComment(
		ctx context.Context,
		workspace types.IDV7,
		c documents.Comment,
		body []documents.NewBlock,
		actor *types.IDV7,
	) error
	DeleteComment(ctx context.Context, workspace types.IDV7, c documents.Comment) error
	CommentTargets(ctx context.Context, bodies []types.IDV7) (map[types.IDV7]documents.CommentTarget, error)
	ListReminders(ctx context.Context, params documents.ListRemindersParams) ([]documents.Reminder, int64, error)
	GetReminder(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		id types.IDV7,
	) (documents.Reminder, error)
	CreateReminder(ctx context.Context, params documents.CreateReminderParams) (documents.Reminder, error)
	UpdateReminder(ctx context.Context, params documents.UpdateReminderParams) (documents.Reminder, error)
	SetReminderDone(ctx context.Context, workspace, user, id types.IDV7, done bool) (documents.Reminder, error)
	SetReminderDisabled(ctx context.Context, workspace, user, id types.IDV7, disabled bool) (documents.Reminder, error)
}

// Calendars is the subset of the calendars handler the calendar tools
// use.
type Calendars interface {
	Calendars(ctx context.Context, workspace types.IDV7, actor calendars.Actor) ([]calendars.Calendar, error)
	Events(
		ctx context.Context,
		workspace, calendar types.IDV7,
		from, to time.Time,
		actor calendars.Actor,
	) ([]calendars.Occurrence, error)
	Event(ctx context.Context, workspace, id types.IDV7, actor calendars.Actor) (calendars.Event, error)
	NextFree(
		ctx context.Context,
		workspace, member types.IDV7,
		minutes *int,
		from *time.Time,
		actor calendars.Actor,
	) (calendars.FreeSlot, error)
	CreateEvent(
		ctx context.Context,
		workspace, calendar types.IDV7,
		params calendars.EventParams,
		actor calendars.Actor,
	) (calendars.Event, error)
	UpdateEvent(
		ctx context.Context,
		workspace, id types.IDV7,
		scope calendars.Scope,
		occurrence *time.Time,
		params calendars.UpdateEventParams,
		actor calendars.Actor,
	) (calendars.Event, error)
	DeleteEvent(
		ctx context.Context,
		workspace, id types.IDV7,
		scope calendars.Scope,
		occurrence *time.Time,
		actor calendars.Actor,
	) error
	Answer(
		ctx context.Context,
		workspace, id types.IDV7,
		occurrence *time.Time,
		answer repository.CalendarAnswer,
		comment string,
		actor calendars.Actor,
	) (calendars.Event, error)
}

// Chats is the subset of the chats handler the channel and reminder tools
// use.
type Chats interface {
	RequireEnabled(ctx context.Context, workspace types.IDV7) error
	ListMine(ctx context.Context, workspace, user types.IDV7, p chats.ListParams) ([]chats.ChatWithMember, error)
	RequireReader(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor chats.Actor,
	) (chats.ChatWithMember, error)
	Quote(ctx context.Context, workspace, id types.IDV7, actor chats.Actor) (chats.Message, chats.ChatWithMember, error)
	Messages(
		ctx context.Context,
		workspace, chat types.IDV7,
		actor chats.Actor,
		p chats.MessagesParams,
	) ([]chats.Message, error)
	Search(
		ctx context.Context,
		workspace types.IDV7,
		actor chats.Actor,
		p chats.SearchParams,
	) ([]chats.SearchResult, bool, error)
	Send(ctx context.Context, workspace, chat types.IDV7, p chats.SendParams, tx ...pgx.Tx) (chats.Message, error)
	OpenForm(
		ctx context.Context,
		workspace, chat, message types.IDV7,
		key string,
		actor chats.Actor,
		tx ...pgx.Tx,
	) (chats.BotForm, bool, error)
	Form(ctx context.Context, workspace, id types.IDV7, actor chats.Actor, tx ...pgx.Tx) (chats.BotForm, error)
	SubmitForm(
		ctx context.Context,
		workspace, id types.IDV7,
		s chats.FormSubmission,
		actor chats.Actor,
		tx ...pgx.Tx,
	) (chats.BotForm, error)
}

// Emoji lists the custom emoji of a workspace, for the emoji tool.
type Emoji interface {
	List(ctx context.Context, workspace types.IDV7) ([]customemoji.Emoji, error)
}

// Guests tells whether people from outside a workspace may join its calls.
type Guests interface {
	Availability(ctx context.Context, workspace types.IDV7) error
}

// Notifications is the subset of the notifications handler the
// notification tools use.
type Notifications interface {
	List(ctx context.Context, params notifications.ListParams) ([]notifications.Notification, int64, error)
	MarkRead(ctx context.Context, workspace, user types.IDV7, ids []types.IDV7) (int64, error)
}

// Files is the subset of the files handler the file tools use.
type Files interface {
	Create(ctx context.Context, params files.CreateParams) (*files.File, error)
	Upload(ctx context.Context, id types.IDV7, body io.Reader) (*files.File, error)
	UploadToken(ctx context.Context, f *files.File) (string, time.Time, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*files.File, error)
	Delete(ctx context.Context, id types.IDV7) error
}
