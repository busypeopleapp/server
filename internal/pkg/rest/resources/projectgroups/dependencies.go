package projectgroups

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/labels"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// Projects is the subset of the projects handler used by the project groups
// resource.
type Projects interface {
	AddGroupMember(ctx context.Context, group, user types.IDV7, isAdmin bool, tx ...pgx.Tx) error
	CreateGroup(ctx context.Context, params module.CreateGroupParams, tx ...pgx.Tx) (module.ProjectGroup, error)
	DeleteGroup(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	GetGroup(ctx context.Context, id types.IDV7, actor module.Actor, tx ...pgx.Tx) (module.ProjectGroup, error)
	GroupLabelCategories(ctx context.Context, group types.IDV7, tx ...pgx.Tx) ([]labels.Category, error)
	ListGroupTaskStatuses(ctx context.Context, group types.IDV7, tx ...pgx.Tx) ([]module.TaskStatus, error)
	GroupTaskStatus(ctx context.Context, group, id types.IDV7, tx ...pgx.Tx) (module.TaskStatus, error)
	CreateTaskStatus(ctx context.Context, params module.CreateTaskStatusParams, tx ...pgx.Tx) (module.TaskStatus, error)
	UpdateTaskStatus(
		ctx context.Context,
		id types.IDV7,
		params module.UpdateTaskStatusParams,
		tx ...pgx.Tx,
	) (module.TaskStatus, error)
	DeleteTaskStatus(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error
	GroupLabelCounts(
		ctx context.Context,
		group types.IDV7,
		projects []types.IDV7,
		tx ...pgx.Tx,
	) (labels.Counts, error)
	GroupLabelsReadable(
		ctx context.Context,
		workspace, group types.IDV7,
		actor module.Actor,
		tx ...pgx.Tx,
	) ([]types.IDV7, error)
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
	GetGroupBySlug(
		ctx context.Context,
		workspace types.IDV7,
		slug string,
		actor module.Actor,
		tx ...pgx.Tx,
	) (module.ProjectGroup, error)
	List(ctx context.Context, params module.ListParams, tx ...pgx.Tx) ([]module.Project, int64, error)
	ListGroups(
		ctx context.Context,
		workspace types.IDV7,
		actor module.Actor,
		limit, offset int32,
		tx ...pgx.Tx,
	) ([]module.ProjectGroup, int64, error)
	RemoveGroupMember(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) error
	SearchGroupMembers(
		ctx context.Context,
		params module.SearchGroupMembersParams,
		tx ...pgx.Tx,
	) ([]module.ProjectMember, int64, error)
	SetGroupAdmin(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) error
	UnsetGroupAdmin(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) error
	UpdateGroup(ctx context.Context, id types.IDV7, params module.UpdateGroupParams, tx ...pgx.Tx) error
}
