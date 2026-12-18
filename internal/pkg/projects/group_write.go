package projects

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxGroupNameLength is the maximum length of a project group name.
	MaxGroupNameLength = 128
	// MaxGroupDescriptionLength is the maximum length of a project group
	// description.
	MaxGroupDescriptionLength = 1024
)

var (
	// ErrInvalidGroupName is returned when a project group name is empty
	// or too long.
	ErrInvalidGroupName = errors.New("invalid project group name")
	// ErrUsedGroupName is returned when a project group name is already
	// taken in the workspace, whatever its case.
	ErrUsedGroupName = errors.New("project group name already used in workspace")
	// ErrUsedGroupSlug is returned when a project group slug is already
	// used by another group of the workspace.
	ErrUsedGroupSlug = errors.New("project group slug already used in workspace")
)

const (
	// defaultGroupSlug is the slug base of a group whose name yields no
	// slug characters (e.g. only emoji).
	defaultGroupSlug = "group"
	// groupNameUnique and groupSlugUnique are the unique indexes of
	// `projects_groups`, told apart when an insert or update violates one.
	groupNameUnique = "projects_groups_workspace_name_unique"
	groupSlugUnique = "projects_groups_workspace_slug_unique"
)

// CreateGroupParams are the parameters to create a project group.
type CreateGroupParams struct {
	Workspace types.IDV7 // Required.
	// Name is required, 1 to [MaxGroupNameLength] characters, unique in
	// the workspace whatever its case.
	Name string
	// Description and LucideIcon are optional: empty stores NULL.
	Description string
	LucideIcon  string
	// Private hides the group from users who are neither its members nor
	// workspace admins.
	Private bool
	// Creator becomes the group's first admin, and is recorded on the
	// admin log. Required: only workspace admins create groups.
	Creator types.IDV7
}

// UpdateGroupParams are the changes to a project group: a nil field is
// left unchanged.
type UpdateGroupParams struct {
	Name *string
	// Slug is the new slug (see [slugs.Valid]), free among the workspace's
	// groups. A rename does not change it.
	Slug        *string
	Description *string
	LucideIcon  *string
	Private     *bool
	// Actor is recorded on the admin log; nil for the system.
	Actor *types.IDV7
}

// CreateGroup creates a project group, its slug picked from its name, with
// its creator as first admin, in one transaction: broker messages, live
// event and admin log included. The caller checks the creator is a
// workspace admin.
func (i *Instance) CreateGroup(ctx context.Context, params CreateGroupParams, tx ...pgx.Tx) (ProjectGroup, error) {
	if params.Name == "" || len([]rune(params.Name)) > MaxGroupNameLength {
		return ProjectGroup{}, fmt.Errorf("%w: must be between 1 and %d characters",
			ErrInvalidGroupName, MaxGroupNameLength)
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return ProjectGroup{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	slug, err := i.freeGroupSlug(ctx, q, params.Workspace, params.Name)
	if err != nil {
		return ProjectGroup{}, err
	}
	row, err := q.InsertProjectGroup(ctx, &repository.InsertProjectGroupParams{
		Workspace:   params.Workspace,
		Name:        params.Name,
		Slug:        slug,
		Description: db.NullString(params.Description),
		LucideIcon:  db.NullString(params.LucideIcon),
		Private:     params.Private,
	})
	if uniqueErr := groupUniqueViolation(err); uniqueErr != nil {
		return ProjectGroup{}, uniqueErr
	}
	if db.IsForeignKeyViolation(err) {
		return ProjectGroup{}, ErrInvalidWorkspace
	}
	if err != nil {
		i.logger.Warn("failed to create project group", zap.Error(err))
		return ProjectGroup{}, db.Error(err)
	}
	if err = i.publishGroupChange(ctx, tx[0], &messages.ProjectGroupCreated{
		GroupID: row.ID, WorkspaceID: row.Workspace,
	}); err != nil {
		return ProjectGroup{}, err
	}
	if err = i.logGroup(ctx, tx[0], row.ID, repository.AdminLogActionCreate, &params.Creator); err != nil {
		return ProjectGroup{}, err
	}
	// A new group has no project: its creator's access changes nowhere.
	if _, err = i.addGroupMember(ctx, q, tx[0], row.ID, row.Workspace, params.Creator, true); err != nil {
		return ProjectGroup{}, err
	}
	// After its creator joined it, so that a private group's audience
	// (its members and the workspace admins) includes them.
	if err = i.publishGroupEvent(ctx, tx[0], row.ID, EventGroupCreated, eventData{}); err != nil {
		return ProjectGroup{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return ProjectGroup{}, err
	}
	g := groupFromDB(row, 1, 1, 0)
	g.setRole(GroupRoleAdmin, false)
	return g, nil
}

// UpdateGroup changes a project group in one transaction: broker message,
// `project_group.updated` live event and admin log included. The caller
// checks the actor may manage the group. A group made private sends its
// event to its new, smaller audience.
func (i *Instance) UpdateGroup(ctx context.Context, id types.IDV7, params UpdateGroupParams, tx ...pgx.Tx) error {
	if params.Name != nil && (*params.Name == "" || len([]rune(*params.Name)) > MaxGroupNameLength) {
		return fmt.Errorf("%w: must be between 1 and %d characters", ErrInvalidGroupName, MaxGroupNameLength)
	}
	if params.Slug != nil && !slugs.Valid(*params.Slug) {
		return ErrInvalidSlug
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if params.Slug != nil {
		// Same workspace lock as CreateGroup, so a new slug can't race a pick.
		if err = i.lockGroupWorkspace(ctx, q, id); err != nil {
			return err
		}
	}
	row, err := q.UpdateProjectGroup(ctx, &repository.UpdateProjectGroupParams{
		ID:          id,
		Name:        db.FromStringPTR(params.Name),
		Slug:        db.FromStringPTR(params.Slug),
		Description: db.FromStringPTR(params.Description),
		LucideIcon:  db.FromStringPTR(params.LucideIcon),
		Private:     db.FromBoolPTR(params.Private),
	})
	if db.IsErrNotFound(err) {
		return ErrNoSuchGroup
	}
	if uniqueErr := groupUniqueViolation(err); uniqueErr != nil {
		return uniqueErr
	}
	if err != nil {
		i.logger.Warn("failed to update project group", zap.Error(err))
		return db.Error(err)
	}
	if err = i.publishGroupChange(ctx, tx[0], &messages.ProjectGroupUpdated{
		GroupID: row.ID, WorkspaceID: row.Workspace,
	}); err != nil {
		return err
	}
	if err = i.publishGroupEvent(ctx, tx[0], row.ID, EventGroupUpdated, eventData{}); err != nil {
		return err
	}
	if err = i.logGroup(ctx, tx[0], row.ID, repository.AdminLogActionUpdate, params.Actor); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// DeleteGroup deletes a project group in one transaction: broker message,
// `project_group.deleted` live event (sent while the group still has its
// audience) and admin log included. Its projects, archived ones included,
// leave it as a move out of the group would take them: each gets a copy
// of the group's label categories its tasks or boards use, its tasks,
// board filters and label activities rewritten to the copies, and a
// `labels.changed`. They are left in no group by the foreign key, each
// with a `project.updated`; its members lose the
// projects they are not a direct member of (boards released as when
// leaving a project, [messages.ProjectsAccessChanged] published). The
// caller checks the actor may manage the group.
func (i *Instance) DeleteGroup(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	scope, err := q.SelectProjectGroupLiveScope(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchGroup
	}
	if err != nil {
		i.logger.Warn("failed to read project group before deleting it", zap.Error(err))
		return db.Error(err)
	}
	access, err := i.readGroupAccess(ctx, q, id, scope.Workspace, nil)
	if err != nil {
		return err
	}
	if access.users, err = q.SelectProjectGroupMemberIDs(ctx, id); err != nil {
		i.logger.Warn("failed to read project group members before deleting it", zap.Error(err))
		return db.Error(err)
	}
	// Its projects leave it with copies of the label categories they use,
	// and of its statuses when they use them.
	if err = i.leaveDeletedGroup(ctx, q, tx[0], id, scope.Workspace, access.projects, actor); err != nil {
		return err
	}
	if err = i.publishGroupEvent(ctx, tx[0], id, EventGroupDeleted, eventData{}); err != nil {
		return err
	}
	deleted, err := q.DeleteProjectGroup(ctx, id)
	if err != nil {
		i.logger.Warn("failed to delete project group", zap.Error(err))
		return db.Error(err)
	}
	if deleted == 0 {
		return ErrNoSuchGroup
	}
	if err = i.publishGroupChange(ctx, tx[0], &messages.ProjectGroupDeleted{
		GroupID: id, WorkspaceID: scope.Workspace,
	}); err != nil {
		return err
	}
	if err = i.publishGroupProjectsLeft(ctx, q, tx[0], access); err != nil {
		return err
	}
	if err = i.logGroup(ctx, tx[0], id, repository.AdminLogActionDelete, actor); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.clearGroupAccessCaches(ctx, access)
	return nil
}

// freeGroupSlug locks the workspace row (so concurrent creations and slug
// changes don't pick the same slug) and returns the slug of `name`, or its
// first free "-N" variant among the workspace's groups.
func (i *Instance) freeGroupSlug(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	name string,
) (string, error) {
	if err := i.lockWorkspaceProjects(ctx, q, workspace); err != nil {
		return "", err
	}
	base := slugs.Base(name, defaultGroupSlug)
	taken, err := q.SelectProjectGroupSlugsLike(
		ctx,
		&repository.SelectProjectGroupSlugsLikeParams{Workspace: workspace, Base: base},
	)
	if err != nil {
		i.logger.Warn("failed to list project group slugs", zap.Error(err))
		return "", db.Error(err)
	}
	return slugs.FirstFree(base, taken), nil
}

// lockGroupWorkspace locks the workspace owning group `id`; see
// [Instance.lockWorkspaceProjects].
func (i *Instance) lockGroupWorkspace(ctx context.Context, q repository.TXQuerier, id types.IDV7) error {
	scope, err := q.SelectProjectGroupLiveScope(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchGroup
	}
	if err != nil {
		i.logger.Warn("failed to read project group before locking its workspace", zap.Error(err))
		return db.Error(err)
	}
	return i.lockWorkspaceProjects(ctx, q, scope.Workspace)
}

// publishGroupChange publishes a broker message about a group, for the
// other packages, in the transaction of the change.
func (i *Instance) publishGroupChange(ctx context.Context, tx pgx.Tx, msg messages.Message) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish project group message: %w", err)
	}
	return nil
}

// logGroup records an admin log entry about a group.
func (i *Instance) logGroup(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	action repository.AdminLogAction,
	actor *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       actor,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeProjectGroup,
		SubjectID:   id.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}

// groupUniqueViolation maps a unique violation on `projects_groups` to
// [ErrUsedGroupSlug] or [ErrUsedGroupName]; nil when `err` is not one.
func groupUniqueViolation(err error) error {
	switch {
	case db.IsUniqueViolationOn(err, groupSlugUnique):
		return ErrUsedGroupSlug
	case db.IsUniqueViolationOn(err, groupNameUnique), db.IsUniqueViolation(err):
		return ErrUsedGroupName
	}
	return nil
}
