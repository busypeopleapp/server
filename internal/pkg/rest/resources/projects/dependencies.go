package projects

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/labels"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// Apps gives the outputs of the AI apps content was written with.
type Apps interface {
	Outputs(ctx context.Context, marks ...*viaapp.Mark) []*viaapprest.ViaAppOutput
}

// Projects is the subset of the projects handler used by the projects resource.
type Projects interface {
	AddMember(
		ctx context.Context,
		project types.IDV7,
		user types.IDV7,
		isAdmin bool,
		admin *types.IDV7,
		tx ...pgx.Tx,
	) error
	BulkUpdateTasks(ctx context.Context, params module.BulkUpdateTasksParams, tx ...pgx.Tx) ([]module.Task, error)
	CloseTaskWithSubTasks(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) (module.Task, error)
	CompleteTaskWithSubTasks(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) (module.Task, error)
	Create(ctx context.Context, params module.CreateParams, tx ...pgx.Tx) (module.Project, error)
	CreateTask(ctx context.Context, params module.CreateTaskParams, tx ...pgx.Tx) (module.Task, error)
	CreateTaskStatus(ctx context.Context, params module.CreateTaskStatusParams, tx ...pgx.Tx) (module.TaskStatus, error)
	Delete(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	DeleteTask(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	DeleteTaskStatus(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (module.Project, error)
	CanManageGroup(ctx context.Context, group types.IDV7, actor module.Actor, tx ...pgx.Tx) (bool, error)
	GroupRefs(
		ctx context.Context,
		ids []types.IDV7,
		actor module.Actor,
		tx ...pgx.Tx,
	) (map[types.IDV7]module.GroupRef, error)
	GetBySlug(ctx context.Context, workspace types.IDV7, slug string, tx ...pgx.Tx) (module.Project, error)
	MyTasks(ctx context.Context, params module.MyTasksParams, tx ...pgx.Tx) ([]module.MyTask, int64, error)
	SearchTasks(
		ctx context.Context,
		actor module.Actor,
		params module.SearchTasksParams,
		tx ...pgx.Tx,
	) ([]module.FoundTask, int64, error)
	ProjectsLabelCategories(
		ctx context.Context,
		projects []types.IDV7,
		tx ...pgx.Tx,
	) (map[types.IDV7][]labels.Category, error)
	GetTaskByNumber(ctx context.Context, workspace types.IDV7, number int64, tx ...pgx.Tx) (module.Task, error)
	GetTask(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (module.Task, error)
	TaskFamily(ctx context.Context, t module.Task, tx ...pgx.Tx) (module.Task, *module.TaskParent, error)
	GetTaskStatus(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (module.TaskStatus, error)
	OwnTaskStatus(ctx context.Context, project, id types.IDV7, tx ...pgx.Tx) (module.TaskStatus, error)
	AddFavorite(ctx context.Context, project, user types.IDV7, tx ...pgx.Tx) error
	RemoveFavorite(ctx context.Context, project, user types.IDV7, tx ...pgx.Tx) error
	MyProjects(ctx context.Context, user, workspace types.IDV7, tx ...pgx.Tx) ([]module.MyProject, error)
	List(ctx context.Context, params module.ListParams, tx ...pgx.Tx) ([]module.Project, int64, error)
	ListActivities(
		ctx context.Context,
		params module.ListActivitiesParams,
		tx ...pgx.Tx,
	) ([]module.Activity, int64, error)
	CountActivities(ctx context.Context, params module.CountActivitiesParams, tx ...pgx.Tx) (int64, error)
	MoveTask(ctx context.Context, params module.MoveTaskParams, tx ...pgx.Tx) (module.Task, error)
	CreateBoard(ctx context.Context, params module.CreateBoardParams, tx ...pgx.Tx) (module.Board, error)
	CloseSprint(ctx context.Context, project types.IDV7, actor *types.IDV7, tx ...pgx.Tx) (module.Sprint, error)
	GetSprint(ctx context.Context, project types.IDV7, number int32, tx ...pgx.Tx) (module.Sprint, error)
	ListSprints(
		ctx context.Context,
		project types.IDV7,
		params module.ListSprintsParams,
		tx ...pgx.Tx,
	) ([]module.Sprint, int64, error)
	CreateMilestone(ctx context.Context, params module.CreateMilestoneParams, tx ...pgx.Tx) (module.Milestone, error)
	GetMilestone(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (module.Milestone, error)
	ListMilestones(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]module.Milestone, error)
	UpdateMilestone(
		ctx context.Context,
		id types.IDV7,
		params module.UpdateMilestoneParams,
		tx ...pgx.Tx,
	) (module.Milestone, error)
	SetMilestoneCompleted(
		ctx context.Context,
		id types.IDV7,
		completed bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (module.Milestone, error)
	DeleteMilestone(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	LabelCategories(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]labels.Category, error)
	LabelCounts(ctx context.Context, project types.IDV7, tx ...pgx.Tx) (labels.Counts, error)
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
	GetBoard(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (module.Board, error)
	GetBoardBySlug(ctx context.Context, project types.IDV7, slug string, tx ...pgx.Tx) (module.Board, error)
	ListBoards(ctx context.Context, params module.ListBoardsParams, tx ...pgx.Tx) ([]module.Board, int64, error)
	UpdateBoard(ctx context.Context, id types.IDV7, params module.UpdateBoardParams, tx ...pgx.Tx) (module.Board, error)
	DeleteBoard(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error
	ListTaskStatuses(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]module.TaskStatus, error)
	ListTasks(ctx context.Context, params module.ListTasksParams, tx ...pgx.Tx) ([]module.Task, int64, error)
	ListTasksNested(
		ctx context.Context,
		params module.ListTasksParams,
		tx ...pgx.Tx,
	) ([]module.NestedTask, int64, error)
	RemoveMember(ctx context.Context, project types.IDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	SearchMembers(
		ctx context.Context,
		params module.SearchMembersParams,
		tx ...pgx.Tx,
	) ([]module.ProjectMember, int64, error)
	SetAdmin(ctx context.Context, project types.IDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	SetTaskArchived(
		ctx context.Context,
		id types.IDV7,
		archived bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (module.Task, error)
	SetTaskClosed(
		ctx context.Context,
		id types.IDV7,
		closed bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (module.Task, error)
	SetTaskCompleted(
		ctx context.Context,
		id types.IDV7,
		completed bool,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (module.Task, error)
	UnsetAdmin(ctx context.Context, project types.IDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	Update(ctx context.Context, id types.IDV7, params module.UpdateParams, tx ...pgx.Tx) (module.Project, error)
	MoveToGroup(
		ctx context.Context,
		project types.IDV7,
		params module.MoveParams,
		tx ...pgx.Tx,
	) (*module.MovePreview, error)
	SwitchStatusesInheritance(
		ctx context.Context,
		project types.IDV7,
		params module.SwitchStatusesParams,
		tx ...pgx.Tx,
	) (*module.StatusesChange, error)
	CanSwitchStatuses(ctx context.Context, p module.Project, actor module.Actor, tx ...pgx.Tx) (bool, error)
	SetArchived(
		ctx context.Context,
		id types.IDV7,
		archived bool,
		admin *types.IDV7,
		tx ...pgx.Tx,
	) (module.Project, error)
	UpdateTask(ctx context.Context, id types.IDV7, params module.UpdateTaskParams, tx ...pgx.Tx) (module.Task, error)
	UpdateTaskStatus(
		ctx context.Context,
		id types.IDV7,
		params module.UpdateTaskStatusParams,
		tx ...pgx.Tx,
	) (module.TaskStatus, error)
}

// Documents is the subset of the documents handler used by the projects resource.
type Documents interface {
	CreateDescription(
		ctx context.Context,
		project types.IDV7,
		profile docsModule.Profile,
		actor *types.IDV7,
		tx ...pgx.Tx,
	) (docsModule.Document, error)
	CreateVersion(ctx context.Context, params docsModule.CreateVersionParams, tx ...pgx.Tx) (docsModule.Version, error)
	List(ctx context.Context, params docsModule.ListParams, tx ...pgx.Tx) ([]docsModule.Document, int64, error)
	TaskThreads(ctx context.Context, task types.IDV7) ([]docsModule.Thread, error)
	CreateTaskThread(
		ctx context.Context,
		params docsModule.CreateTaskThreadParams,
		tx ...pgx.Tx,
	) (docsModule.Thread, error)
	ReplyTask(
		ctx context.Context,
		workspace types.IDV7,
		task module.Task,
		thread types.IDV7,
		body []docsModule.NewBlock,
		actor types.IDV7,
	) (docsModule.Comment, error)
	TaskComment(ctx context.Context, task module.Task, id types.IDV7) (docsModule.Comment, error)
	EditComment(
		ctx context.Context,
		workspace types.IDV7,
		c docsModule.Comment,
		body []docsModule.NewBlock,
		actor *types.IDV7,
	) error
	DeleteComment(ctx context.Context, workspace types.IDV7, c docsModule.Comment) error
	AddCommentReaction(ctx context.Context, workspace types.IDV7, c docsModule.Comment, reaction string,
		actor types.IDV7) error
	RemoveCommentReaction(ctx context.Context, workspace types.IDV7, c docsModule.Comment, reaction string,
		actor types.IDV7) error
	LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error)
	MarkdownBlocks(ctx context.Context, workspace types.IDV7, markdown string) ([]docsModule.NewBlock, error)
	MarkdownLinks(ctx context.Context, workspace types.IDV7) (docsModule.LinkBase, error)
}
