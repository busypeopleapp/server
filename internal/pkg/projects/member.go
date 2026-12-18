package projects

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ProjectMemberInfos contains information about a (user, project)
// membership lookup. The struct is always returned non-nil from
// [Project.GetMemberInfos]; `Member` is the source of truth for whether
// the user belongs to the project. `Admin` and `Since` are only
// meaningful when `Member` is true.
//
// Both the positive ("is a member") and the negative ("is not a member")
// outcomes are cached, so repeated IsMember/IsAdmin checks for the same
// (user, project) — including for non-members — do not hit the database.
type ProjectMemberInfos struct {
	// Where the membership and the admin right come from: the project's
	// own members, its group's, or both.
	Membership

	Member bool      `json:"member"`         // True if the user is a member of the project.
	Admin  bool      `json:"admin"`          // True if the user is also an admin (only meaningful when Member is true).
	Since  time.Time `json:"since,omitzero"` // When the user joined; zero time if not a member.
}

// Membership says where a member's rights in a project come from: the
// project's own members (users_projects), the members of its group, or
// both. A member's rights are the union of both.
type Membership struct {
	Direct      bool `json:"direct,omitempty"`       // One of the project's own members.
	DirectAdmin bool `json:"direct_admin,omitempty"` // One of the project's own admins.
	GroupMember bool `json:"group_member,omitempty"` // A member of the project's group, admin or not.
	GroupAdmin  bool `json:"group_admin,omitempty"`  // An admin of the project's group.
}

// MemberSource selects members by where their membership comes from.
type MemberSource string

const (
	// MemberSourceProject selects the project's own members.
	MemberSourceProject MemberSource = "project"
	// MemberSourceGroup selects the members of the project's group.
	MemberSourceGroup MemberSource = "group"
)

// GetMemberInfos returns the membership information for (user, project).
// The returned value is never nil on a nil error: callers should read
// `infos.Member` (and, if true, `infos.Admin` / `infos.Since`).
func (p *ProjectInstance) GetMemberInfos(
	ctx context.Context,
	user types.IDV7,
	tx ...pgx.Tx,
) (*ProjectMemberInfos, error) {
	var infos *ProjectMemberInfos
	if err := p.cache.Once(
		ctx,
		getProjectMemberInfosCacheKey(user, p.ID()),
		&infos,
		projectCacheTTL,
		func(ctx context.Context) (any, error) {
			row, err := repository.QWithOptionalTX(p.db.Read().GetRepository(), tx...).
				SelectUserProjectInfos(ctx, &repository.SelectUserProjectInfosParams{
					Project: p.data.ID,
					User:    user,
				})
			if db.IsErrNotFound(err) {
				// Cache the negative result so subsequent IsMember /
				// IsAdmin calls for non-members do not re-hit the DB.
				return &ProjectMemberInfos{}, nil
			}
			if err != nil {
				return nil, err
			}
			return &ProjectMemberInfos{
				Member:      true,
				Admin:       row.IsAdmin,
				Since:       row.AddedOn,
				Direct:      row.Direct,
				DirectAdmin: row.DirectAdmin,
				GroupMember: row.GroupMember,
				GroupAdmin:  row.GroupAdmin,
			}, nil
		},
	); err != nil {
		p.logger.Error(
			"failed to get membership information of a user",
			zap.Error(err),
			zap.String("user_id", user.String()),
		)
		return nil, db.Error(err)
	}

	return infos, nil
}

// IsMember checks if a user is a member of the project specified by a given identifier.
func (i *Instance) IsMember(ctx context.Context, project types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	p, err := i.Get(ctx, project, tx...)
	if err != nil {
		return false, err
	}
	return p.IsMember(ctx, user, tx...)
}

// IsMember checks if a user is a member of the project.
func (p *ProjectInstance) IsMember(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	infos, err := p.GetMemberInfos(ctx, user, tx...)
	if err != nil {
		return false, err
	}
	return infos.Member, nil
}

// IsAdmin tells if the given user identifier is an admin of the project specified by a given identifier.
func (i *Instance) IsAdmin(ctx context.Context, project types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	p, err := i.Get(ctx, project, tx...)
	if err != nil {
		return false, err
	}
	return p.IsAdmin(ctx, user, tx...)
}

// IsAdmin checks if a user is a member of the project and admin.
func (p *ProjectInstance) IsAdmin(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	infos, err := p.GetMemberInfos(ctx, user, tx...)
	if err != nil {
		return false, err
	}
	return infos.Member && infos.Admin, nil
}

// AddMember adds a user to a project. Idempotent — re-adding an existing
// member is a no-op (no broker message, no admin log).
func (i *Instance) AddMember(
	ctx context.Context,
	project types.IDV7,
	user types.IDV7,
	isAdmin bool,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleMember(ctx, project, user, isAdmin, admin, memberAdded, tx...)
}

// AddMemberWithWorkspace adds a user to a project as a member, as part of
// adding them to the workspace: like [Instance.AddMember], but the
// workspace's mail lists the project, so no mail of its own is sent
// (`ProjectAddedMember.WithWorkspace`).
func (i *Instance) AddMemberWithWorkspace(
	ctx context.Context,
	project, user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleMember(ctx, project, user, false, admin, memberAddedWithWorkspace, tx...)
}

// RemoveMember removes a user from a project. Idempotent — removing a
// non-member is a no-op (no error, no broker message, no activity).
// The leaving user's private boards are deleted and their shared boards
// lose their owner (see [Board]).
func (i *Instance) RemoveMember(
	ctx context.Context,
	project types.IDV7,
	user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleMember(ctx, project, user, false, admin, memberRemoved, tx...)
}

// memberChange is how [Instance.toggleMember] changes a membership.
type memberChange int

const (
	memberRemoved memberChange = iota
	memberAdded
	memberAddedWithWorkspace
)

func (i *Instance) toggleMember(
	ctx context.Context,
	project types.IDV7,
	user types.IDV7,
	isAdmin bool,
	admin *types.IDV7,
	change memberChange,
	tx ...pgx.Tx,
) error {
	toggle := change != memberRemoved
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	before, err := i.membership(ctx, q, project, user)
	if err != nil {
		return err
	}
	if !toggle && !before.Direct && before.GroupMember {
		return i.inheritedError(ctx, project, ErrProjectMemberInherited, tx...)
	}

	unchanged, err := i.applyMembership(ctx, q, project, user, isAdmin, toggle)
	if err != nil {
		return err
	}
	if unchanged {
		return nil // already a member / not a member, idempotent — skip publish/log
	}
	if err = i.publishMemberChange(ctx, q, tx[0], project, user, before, isAdmin, change, admin); err != nil {
		return err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}

	i.cache.Delete(ctx, getProjectMemberInfosCacheKey(user, project))
	i.invalidateUserProjectsCache(ctx, project, user)
	// Refresh `member_count` (and, when the new member is added straight
	// as admin, `admin_count`) baked into the cached project row.
	// Invalidated AFTER `invalidateUserProjectsCache` so its inner
	// `Get(project)` workspace lookup still hits the cache.
	i.cache.Delete(ctx, getProjectIDCacheKey(project))
	return nil
}

// publishMemberChange publishes and records a change of a project's own
// members, as the user's effective membership changed: a member the
// group still gives keeps their access (only `member.updated` is
// published), anyone else joins or leaves.
func (i *Instance) publishMemberChange(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project, user types.IDV7,
	before *ProjectMemberInfos,
	isAdmin bool,
	change memberChange,
	admin *types.IDV7,
) error {
	toggle := change != memberRemoved
	if before.GroupMember {
		// Their access does not change: the group gives it.
		gainsAdmin := toggle && isAdmin && !before.Admin
		losesAdmin := !toggle && before.DirectAdmin && !before.GroupAdmin
		if gainsAdmin || losesAdmin {
			if err := i.publishProjectAdmin(ctx, tx, project, user, gainsAdmin); err != nil {
				return err
			}
			return i.recordAdminActivity(ctx, tx, project, user, gainsAdmin, admin)
		}
		return i.publishFreshEvent(ctx, tx, project, EventMemberUpdated, eventData{User: &user})
	}

	if !toggle {
		if err := i.releaseMemberBoards(ctx, q, project, user); err != nil {
			return err
		}
	}
	if err := i.publishProjectMember(ctx, tx, project, user, change); err != nil {
		return err
	}
	if err := i.recordMemberActivity(ctx, tx, project, user, toggle, admin); err != nil {
		return err
	}
	// When AddMember promotes the user straight to admin, emit the
	// matching grant-admin event + activity entry too. Consumers that
	// care about role get a `ProjectGrantAdmin` follow-up after the
	// `ProjectAddedMember`. Removal does not emit a revoke event: the
	// user is no longer a member at all.
	if toggle && isAdmin {
		if err := i.publishProjectAdmin(ctx, tx, project, user, true); err != nil {
			return err
		}
		return i.recordAdminActivity(ctx, tx, project, user, true, admin)
	}
	return nil
}

// membership reads the user's effective membership of the project, in
// the transaction of a change; a non-member has a zero one.
func (i *Instance) membership(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
) (*ProjectMemberInfos, error) {
	row, err := q.SelectUserProjectInfos(ctx, &repository.SelectUserProjectInfosParams{Project: project, User: user})
	if db.IsErrNotFound(err) {
		return &ProjectMemberInfos{}, nil
	}
	if err != nil {
		i.logger.Warn("failed to read project membership", zap.Error(err))
		return nil, db.Error(err)
	}
	return &ProjectMemberInfos{
		Member:      true,
		Admin:       row.IsAdmin,
		Since:       row.AddedOn,
		Direct:      row.Direct,
		DirectAdmin: row.DirectAdmin,
		GroupMember: row.GroupMember,
		GroupAdmin:  row.GroupAdmin,
	}, nil
}

// inheritedError returns `err` ([ErrProjectMemberInherited] or
// [ErrProjectAdminInherited]) with the project's group.
func (i *Instance) inheritedError(ctx context.Context, project types.IDV7, err error, tx ...pgx.Tx) error {
	p, getErr := i.Get(ctx, project, tx...)
	if getErr != nil {
		return getErr
	}
	group := p.Group()
	if group == nil {
		return err
	}
	refs, refErr := i.GroupRefs(ctx, []types.IDV7{*group}, Actor{Workspace: Admin(true)}, tx...)
	if refErr != nil {
		return refErr
	}
	return &InheritedError{Err: err, Group: refs[*group]}
}

// invalidateUserProjectsCache deletes the cached user-projects list for
// (user, workspace) where the workspace is resolved from the project. A
// failure to resolve (e.g. project was concurrently deleted) is logged
// and swallowed — the cache self-heals at TTL.
func (i *Instance) invalidateUserProjectsCache(ctx context.Context, project, user types.IDV7) {
	p, err := i.Get(ctx, project)
	if err != nil {
		i.logger.Debug(
			"skipping user projects cache invalidation: project lookup failed",
			zap.String("project_id", project.String()),
			zap.Error(err),
		)
		return
	}
	i.cache.Delete(ctx, getUserProjectsCacheKey(user, p.Workspace()))
}

// applyMembership inserts (toggle) or deletes the membership row. It
// returns unchanged=true when the row was already in the target state, so
// the caller skips publish/log.
func (i *Instance) applyMembership(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
	isAdmin, toggle bool,
) (bool, error) {
	if toggle {
		return i.insertMember(ctx, q, project, user, isAdmin)
	}
	return i.deleteMember(ctx, q, project, user)
}

// insertMember performs the add-member side of toggleMember. It returns
// done=true when the SQL insert hit a unique-violation — the user is
// already a member — so the caller skips publish/log. We don't probe with
// a SELECT first: the unique index on `users_projects(user, project)` is
// the source of truth, and the violation path is the one we'd take in a
// race anyway.
func (i *Instance) insertMember(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
	isAdmin bool,
) (bool, error) {
	_, err := q.InsertUserProject(ctx, &repository.InsertUserProjectParams{
		User:    user,
		Project: project,
		IsAdmin: isAdmin,
	})
	if db.IsUniqueViolation(err) {
		return true, nil
	}
	if err != nil {
		i.logger.Warn(
			"failed to add member to project",
			zap.String("project_id", project.String()),
			zap.String("user_id", user.String()),
			zap.Error(err),
		)
		return false, fmt.Errorf("failed to add member to project: %w", err)
	}
	return false, nil
}

// deleteMember performs the remove-member side of toggleMember. It
// returns done=true when no row was deleted — the user was not a member —
// so the caller skips publish/log, mirroring [Instance.insertMember].
func (i *Instance) deleteMember(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
) (bool, error) {
	deleted, err := q.DeleteUserProject(ctx, &repository.DeleteUserProjectParams{
		User:    user,
		Project: project,
	})
	if err != nil {
		i.logger.Warn(
			"failed to remove member from project",
			zap.String("project_id", project.String()),
			zap.String("user_id", user.String()),
			zap.Error(err),
		)
		return false, fmt.Errorf("failed to remove member from project: %w", err)
	}
	return deleted == 0, nil
}

func (i *Instance) publishProjectMember(
	ctx context.Context,
	tx pgx.Tx,
	project, user types.IDV7,
	change memberChange,
) error {
	var msg messages.Message
	added := change != memberRemoved
	if added {
		msg = &messages.ProjectAddedMember{
			ProjectID: project, UserID: user, WithWorkspace: change == memberAddedWithWorkspace,
		}
	} else {
		msg = messages.NewProjectRemovedMember(project, user)
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish project member message: %w", err)
	}
	if added {
		return i.publishFreshEvent(ctx, tx, project, EventMemberAdded, eventData{User: &user})
	}
	return i.publishFreshEvent(ctx, tx, project, EventMemberRemoved, eventData{User: &user}, user)
}

// recordMemberActivity records the project-activity row for an
// AddMember / RemoveMember operation. The activity feed replaces the
// old `admin_logs.project_members` audit entries — member changes are
// project-scoped events that belong in the project activity feed, not
// the instance-wide admin log.
//
// `actor` is the user that performed the action. If nil (system or
// seed flow), no activity is recorded — the activity table requires a
// non-null `user` and "(unknown) added X" carries no value to the feed.
func (i *Instance) recordMemberActivity(
	ctx context.Context,
	tx pgx.Tx,
	project, user types.IDV7,
	added bool,
	actor *types.IDV7,
) error {
	if actor == nil {
		return nil
	}
	action := repository.ProjectActivityActionCreate
	if !added {
		action = repository.ProjectActivityActionDelete
	}
	if _, err := i.RecordActivity(ctx, RecordActivityParams{
		User:      *actor,
		Project:   project,
		Subject:   repository.ProjectActivitySubjectMember,
		SubjectID: user,
		Action:    action,
	}, tx); err != nil {
		return fmt.Errorf("failed to record project member activity: %w", err)
	}
	return nil
}

// SetAdmin sets the admin flag for a project member.
func (i *Instance) SetAdmin(
	ctx context.Context,
	project types.IDV7,
	user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleAdmin(ctx, project, user, admin, true, tx...)
}

// UnsetAdmin unsets the admin flag for a project member.
func (i *Instance) UnsetAdmin(
	ctx context.Context,
	project types.IDV7,
	user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleAdmin(ctx, project, user, admin, false, tx...)
}

func (i *Instance) toggleAdmin(
	ctx context.Context,
	project types.IDV7,
	user types.IDV7,
	admin *types.IDV7,
	toggle bool,
	tx ...pgx.Tx,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	before, err := i.membership(ctx, q, project, user)
	if err != nil {
		return err
	}
	if toggle {
		err = i.grantAdmin(ctx, q, tx[0], project, user, before, admin)
	} else {
		err = i.revokeAdmin(ctx, q, tx[0], project, user, before, admin, tx...)
	}
	if err != nil {
		return err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}

	i.cache.Delete(ctx, getProjectMemberInfosCacheKey(user, project))
	if !before.Member {
		i.invalidateUserProjectsCache(ctx, project, user)
	}
	// Refresh `admin_count` baked into the cached project row.
	i.cache.Delete(ctx, getProjectIDCacheKey(project))
	return nil
}

// grantAdmin makes the user one of the project's own admins, adding them
// to its own members when they are not one: a member through the group
// only, or not a member at all, who then joins the project.
func (i *Instance) grantAdmin(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project, user types.IDV7,
	before *ProjectMemberInfos,
	admin *types.IDV7,
) error {
	if !before.Member {
		// Someone who is not a member joins the project: only an active
		// member of its workspace may.
		p, err := i.Get(ctx, project, tx)
		if err != nil {
			return err
		}
		present, err := i.workspaces.ActiveMembersIn(ctx, p.Workspace(), []types.IDV7{user}, tx)
		if err != nil {
			return err
		}
		if len(present) == 0 {
			return fmt.Errorf("%w: %s", ErrInvalidUser, user)
		}
	}
	changed, err := q.UpsertUserProjectAdmin(
		ctx,
		&repository.UpsertUserProjectAdminParams{User: user, Project: project},
	)
	if err != nil {
		i.logger.Warn("failed to update project admin", zap.Error(err))
		return db.Error(err)
	}
	switch {
	case changed == 0:
		return nil // Already one of its own admins.
	case !before.Member:
		return i.publishMemberChange(ctx, q, tx, project, user, before, true, memberAdded, admin)
	case before.Admin:
		// Already admin through the group: only where it comes from changed.
		return i.publishFreshEvent(ctx, tx, project, EventMemberUpdated, eventData{User: &user})
	}
	if err = i.publishProjectAdmin(ctx, tx, project, user, true); err != nil {
		return err
	}
	return i.recordAdminActivity(ctx, tx, project, user, true, admin)
}

// revokeAdmin revokes the user's own admin right of the project. An admin
// right the group gives cannot be revoked here
// ([ErrProjectAdminInherited]).
func (i *Instance) revokeAdmin(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project, user types.IDV7,
	before *ProjectMemberInfos,
	admin *types.IDV7,
	txs ...pgx.Tx,
) error {
	if before.GroupAdmin && !before.DirectAdmin {
		return i.inheritedError(ctx, project, ErrProjectAdminInherited, txs...)
	}
	if !before.DirectAdmin {
		return nil // Not an admin: nothing to revoke.
	}
	if err := q.UpdateUserProjectAdmin(ctx, &repository.UpdateUserProjectAdminParams{
		User:    user,
		Project: project,
		IsAdmin: false,
	}); err != nil {
		i.logger.Warn("failed to update project admin", zap.Error(err))
		return db.Error(err)
	}
	if before.GroupAdmin {
		// Still admin through the group: only where it comes from changed.
		return i.publishFreshEvent(ctx, tx, project, EventMemberUpdated, eventData{User: &user})
	}
	if err := i.publishProjectAdmin(ctx, tx, project, user, false); err != nil {
		return err
	}
	return i.recordAdminActivity(ctx, tx, project, user, false, admin)
}

func (i *Instance) publishProjectAdmin(
	ctx context.Context,
	tx pgx.Tx,
	project, user types.IDV7,
	admin bool,
) error {
	var msg messages.Message

	if admin {
		msg = messages.NewProjectGrantAdmin(project, user)
	} else {
		msg = messages.NewProjectRevokeAdmin(project, user)
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish project admin message: %w", err)
	}
	return i.publishFreshEvent(ctx, tx, project, EventMemberUpdated, eventData{User: &user})
}

// recordAdminActivity records the project-activity row for a
// SetAdmin / UnsetAdmin operation (or for an AddMember(...isAdmin=true)
// follow-up). Same actor-required rule as `recordMemberActivity`.
func (i *Instance) recordAdminActivity(
	ctx context.Context,
	tx pgx.Tx,
	project, user types.IDV7,
	granted bool,
	actor *types.IDV7,
) error {
	if actor == nil {
		return nil
	}
	action := repository.ProjectActivityActionCreate
	if !granted {
		action = repository.ProjectActivityActionDelete
	}
	if _, err := i.RecordActivity(ctx, RecordActivityParams{
		User:      *actor,
		Project:   project,
		Subject:   repository.ProjectActivitySubjectAdmin,
		SubjectID: user,
		Action:    action,
	}, tx); err != nil {
		return fmt.Errorf("failed to record project admin activity: %w", err)
	}
	return nil
}

func getProjectMemberInfosCacheKey(user types.IDV7, project types.IDV7) string {
	return fmt.Sprintf("project_member_infos:%s:%s", user.String(), project.String())
}
