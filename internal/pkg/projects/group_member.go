package projects

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// SearchGroupMembersParams are the parameters to search the members of a
// project group, as [SearchMembersParams] for a project.
type SearchGroupMembersParams struct {
	Group     types.IDV7 // Required.
	Workspace types.IDV7 // Required (used to scope the names join).
	// Text is split on whitespace into words, each found, case- and
	// accent-insensitive, inside the first name, last name, email or
	// nickname.
	Text      *string
	Email     *string      // Exact email match.
	Users     []types.IDV7 // Match any of these user ids (empty for no filter).
	AdminOnly bool         // If true, only return group admins.
	Limit     int32
	Offset    int32
}

// SearchGroupMembers searches the members of a project group, with the
// total for pagination. `IsAdmin` of each is the GROUP admin flag.
func (i *Instance) SearchGroupMembers(
	ctx context.Context,
	params SearchGroupMembersParams,
	tx ...pgx.Tx,
) ([]ProjectMember, int64, error) {
	dbParams := &repository.SearchProjectGroupMembersParams{
		GroupID:   params.Group,
		Workspace: params.Workspace,
		UserIds:   params.Users,
		Lim:       params.Limit,
		Off:       params.Offset,
	}
	if params.Text != nil {
		dbParams.Words, dbParams.RankPatterns = db.SearchWords(*params.Text)
	}
	if params.Email != nil {
		dbParams.Email = db.FromString(*params.Email)
	}
	if params.AdminOnly {
		dbParams.Admin = db.FromBool(true)
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SearchProjectGroupMembers(ctx, dbParams)
	if err != nil {
		i.logger.Warn("failed to search project group members", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	return i.membersFromRows(ctx, params.Workspace,
		slicesteroid.Map(rows, func(r *repository.SearchProjectGroupMembersRow) *repository.SearchProjectMembersRow {
			return (*repository.SearchProjectMembersRow)(r)
		}))
}

// AddGroupMember adds an active member of the group's workspace to the
// group, as admin when `isAdmin`. Idempotent: adding a member changes
// nothing, even when `isAdmin` differs (see [Instance.SetGroupAdmin]).
// [ErrInvalidUser] when the user is not an active member of the workspace.
// The caller checks the actor may manage the group.
func (i *Instance) AddGroupMember(ctx context.Context, group, user types.IDV7, isAdmin bool, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	workspace, err := i.requireWorkspaceMemberOfGroup(ctx, q, group, user, tx...)
	if err != nil {
		return err
	}
	access, err := i.addGroupMember(ctx, q, tx[0], group, workspace, user, isAdmin)
	if err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.clearGroupAccessCaches(ctx, access)
	return nil
}

// RemoveGroupMember removes a user from a project group, who loses the
// projects of the group they are not a direct member of (their boards
// there released as when leaving a project). Idempotent: removing a
// non-member changes nothing. [ErrNoSuchGroup] for a missing group. The
// caller checks the actor may manage the group.
func (i *Instance) RemoveGroupMember(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	workspace, err := i.groupWorkspace(ctx, q, group)
	if err != nil {
		return err
	}
	access, err := i.readGroupAccess(ctx, q, group, workspace, &user)
	if err != nil {
		return err
	}
	deleted, err := q.DeleteProjectGroupMember(ctx, &repository.DeleteProjectGroupMemberParams{
		GroupID: group, UserID: user,
	})
	if err != nil {
		i.logger.Warn("failed to remove project group member", zap.Error(err))
		return db.Error(err)
	}
	if deleted == 0 {
		return db.CommitIfOwned(ctx, &ownTx)
	}
	if err = i.publishGroupMemberChange(ctx, tx[0], group, user, &messages.ProjectGroupRemovedMember{
		GroupID: group, UserID: user,
	}); err != nil {
		return err
	}
	if err = i.publishMemberAccess(ctx, q, tx[0], access, user, false); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.clearGroupAccessCaches(ctx, access)
	return nil
}

// SetGroupAdmin makes a user admin of a project group. Someone who is not
// a member yet joins it as admin, when an active member of the workspace
// ([ErrInvalidUser] otherwise). Idempotent. The caller checks the actor
// may manage the group.
func (i *Instance) SetGroupAdmin(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) error {
	return i.toggleGroupAdmin(ctx, group, user, true, tx...)
}

// UnsetGroupAdmin takes the admin right of a project group from a user,
// who stays a member. Idempotent: a non-admin or a non-member changes
// nothing. The caller checks the actor may manage the group.
func (i *Instance) UnsetGroupAdmin(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) error {
	return i.toggleGroupAdmin(ctx, group, user, false, tx...)
}

func (i *Instance) toggleGroupAdmin(ctx context.Context, group, user types.IDV7, admin bool, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	changed, err := q.UpdateProjectGroupMemberAdmin(ctx, &repository.UpdateProjectGroupMemberAdminParams{
		GroupID: group, UserID: user, IsAdmin: admin,
	})
	if err != nil {
		i.logger.Warn("failed to change project group admin", zap.Error(err))
		return db.Error(err)
	}
	var access *groupAccess
	switch {
	case changed > 0:
		access, err = i.changeGroupAdmin(ctx, q, tx[0], group, user, admin)
	case admin:
		// Not changed: either already admin, or not a member, who joins as
		// admin (an already admin member makes the insert a no-op).
		var workspace types.IDV7
		if workspace, err = i.requireWorkspaceMemberOfGroup(ctx, q, group, user, tx...); err != nil {
			return err
		}
		access, err = i.addGroupMember(ctx, q, tx[0], group, workspace, user, true)
	}
	if err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.clearGroupAccessCaches(ctx, access)
	return nil
}

// changeGroupAdmin publishes a changed group admin right: the group's
// message and live event, and `member.updated` on each of its projects.
func (i *Instance) changeGroupAdmin(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	group, user types.IDV7,
	admin bool,
) (*groupAccess, error) {
	var msg messages.Message = &messages.ProjectGroupRevokeAdmin{GroupID: group, UserID: user}
	if admin {
		msg = &messages.ProjectGroupGrantAdmin{GroupID: group, UserID: user}
	}
	if err := i.publishGroupMemberChange(ctx, tx, group, user, msg); err != nil {
		return nil, err
	}
	workspace, err := i.groupWorkspace(ctx, q, group)
	if err != nil {
		return nil, err
	}
	projects, err := q.SelectProjectGroupProjectIDs(ctx, group)
	if err != nil {
		i.logger.Warn("failed to read the projects of a project group", zap.Error(err))
		return nil, db.Error(err)
	}
	access := &groupAccess{workspace: workspace, projects: projects, users: []types.IDV7{user}}
	if err = i.publishMembersUpdated(ctx, tx, access, user); err != nil {
		return nil, err
	}
	return access, nil
}

// addGroupMember inserts a membership and, when it is new, publishes it
// (and the admin right) and what it gives on the group's projects. It
// returns the access to clear from the caches after the commit, nil when
// nothing changed.
func (i *Instance) addGroupMember(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	group, workspace, user types.IDV7,
	isAdmin bool,
) (*groupAccess, error) {
	added, err := q.InsertProjectGroupMember(ctx, &repository.InsertProjectGroupMemberParams{
		GroupID: group, UserID: user, IsAdmin: isAdmin,
	})
	if err != nil {
		i.logger.Warn("failed to add project group member", zap.Error(err))
		return nil, db.Error(err)
	}
	if added == 0 {
		return nil, nil
	}
	if err = i.publishGroupMemberChange(ctx, tx, group, user, &messages.ProjectGroupAddedMember{
		GroupID: group, UserID: user,
	}); err != nil {
		return nil, err
	}
	if isAdmin {
		// One live event covers both: the member joined as admin.
		if err = i.publishGroupChange(
			ctx,
			tx,
			&messages.ProjectGroupGrantAdmin{GroupID: group, UserID: user},
		); err != nil {
			return nil, err
		}
	}
	access, err := i.readGroupAccess(ctx, q, group, workspace, &user)
	if err != nil {
		return nil, err
	}
	if err = i.publishMemberAccess(ctx, q, tx, access, user, true); err != nil {
		return nil, err
	}
	return access, nil
}

// requireWorkspaceMemberOfGroup checks `user` is an active member of the
// group's workspace ([ErrInvalidUser]), and returns the workspace;
// [ErrNoSuchGroup] for a missing group.
func (i *Instance) requireWorkspaceMemberOfGroup(
	ctx context.Context,
	q repository.TXQuerier,
	group, user types.IDV7,
	tx ...pgx.Tx,
) (types.IDV7, error) {
	workspace, err := i.groupWorkspace(ctx, q, group)
	if err != nil {
		return types.IDV7{}, err
	}
	present, err := i.workspaces.ActiveMembersIn(ctx, workspace, []types.IDV7{user}, tx...)
	if err != nil {
		return types.IDV7{}, err
	}
	if len(present) == 0 {
		return types.IDV7{}, fmt.Errorf("%w: %s", ErrInvalidUser, user)
	}
	return workspace, nil
}

// groupWorkspace reads the workspace of a group in the transaction of a
// change; [ErrNoSuchGroup] for a missing group.
func (i *Instance) groupWorkspace(ctx context.Context, q repository.TXQuerier, group types.IDV7) (types.IDV7, error) {
	scope, err := q.SelectProjectGroupLiveScope(ctx, group)
	if db.IsErrNotFound(err) {
		return types.IDV7{}, ErrNoSuchGroup
	}
	if err != nil {
		i.logger.Warn("failed to read project group", zap.Error(err))
		return types.IDV7{}, db.Error(err)
	}
	return scope.Workspace, nil
}

// publishGroupMemberChange publishes a broker message about member `user`
// of the group, and the `project_group.members.changed` live event.
func (i *Instance) publishGroupMemberChange(
	ctx context.Context,
	tx pgx.Tx,
	group, user types.IDV7,
	msg messages.Message,
) error {
	if err := i.publishGroupChange(ctx, tx, msg); err != nil {
		return err
	}
	return i.publishGroupEvent(ctx, tx, group, EventGroupMembersChanged, eventData{User: &user})
}
