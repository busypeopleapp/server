package projects

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// groupAccess is what a change of a group's members does to the group's
// projects: read in the transaction of the change, published in it, and
// used to clear the caches after its commit.
type groupAccess struct {
	workspace types.IDV7
	// projects are every project of the group.
	projects []types.IDV7
	// users are the members whose rights changed.
	users []types.IDV7
	// inherited lists, per user, the projects only the group gives them:
	// those they gain or lose.
	inherited map[types.IDV7][]types.IDV7
}

// readGroupAccess reads the projects of a group and, for `user` (every
// member when nil), those only the group gives them. Read while the
// membership exists: after adding it, before removing it.
func (i *Instance) readGroupAccess(
	ctx context.Context,
	q repository.TXQuerier,
	group, workspace types.IDV7,
	user *types.IDV7,
) (*groupAccess, error) {
	projects, err := q.SelectProjectGroupProjectIDs(ctx, group)
	if err != nil {
		i.logger.Warn("failed to read the projects of a project group", zap.Error(err))
		return nil, db.Error(err)
	}
	a := &groupAccess{workspace: workspace, projects: projects, inherited: map[types.IDV7][]types.IDV7{}}
	if user != nil {
		a.users = []types.IDV7{*user}
	}
	if len(projects) == 0 {
		return a, nil
	}
	rows, err := q.SelectProjectGroupInheritedAccess(ctx, &repository.SelectProjectGroupInheritedAccessParams{
		GroupID: group, UserID: types.NewNullIDV7FromIDV7(user),
	})
	if err != nil {
		i.logger.Warn("failed to read the access a project group gives", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, r := range rows {
		a.inherited[r.User] = append(a.inherited[r.User], r.Project)
	}
	return a, nil
}

// publishMemberAccess publishes, on each project of the group, what the
// change of `user`'s group membership did: `member.added` (gained) or
// `member.removed` (lost, their boards released as when leaving the
// project) where only the group gives them the project, `member.updated`
// elsewhere; then the [messages.ProjectsAccessChanged] of the projects
// gained or lost.
func (i *Instance) publishMemberAccess(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	a *groupAccess,
	user types.IDV7,
	gained bool,
) error {
	inherited := a.inherited[user]
	only := make(map[types.IDV7]bool, len(inherited))
	for _, project := range inherited {
		only[project] = true
	}
	for _, project := range a.projects {
		var err error
		switch {
		case !only[project]:
			err = i.publishFreshEvent(ctx, tx, project, EventMemberUpdated, eventData{User: &user})
		case gained:
			err = i.publishFreshEvent(ctx, tx, project, EventMemberAdded, eventData{User: &user})
		default:
			if err = i.releaseMemberBoards(ctx, q, project, user); err == nil {
				err = i.publishFreshEvent(ctx, tx, project, EventMemberRemoved, eventData{User: &user}, user)
			}
		}
		if err != nil {
			return err
		}
	}
	if gained {
		return i.publishAccessChanged(ctx, tx, a.workspace, user, inherited, nil)
	}
	return i.publishAccessChanged(ctx, tx, a.workspace, user, nil, inherited)
}

// publishMembersUpdated publishes `member.updated` about `user` on each
// project of the group (a group admin right changed).
func (i *Instance) publishMembersUpdated(ctx context.Context, tx pgx.Tx, a *groupAccess, user types.IDV7) error {
	for _, project := range a.projects {
		if err := i.publishFreshEvent(ctx, tx, project, EventMemberUpdated, eventData{User: &user}); err != nil {
			return err
		}
	}
	return nil
}

// publishAccessChanged publishes the projects a user gained or lost
// through a group, for their own sockets. Nothing when both are empty.
func (i *Instance) publishAccessChanged(
	ctx context.Context,
	tx pgx.Tx,
	workspace, user types.IDV7,
	gained, lost []types.IDV7,
) error {
	if len(gained) == 0 && len(lost) == 0 {
		return nil
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelProjects,
		&messages.ProjectsAccessChanged{WorkspaceID: workspace, UserID: user, Gained: gained, Lost: lost},
		broker.WithTX(tx),
		broker.WithRoutingKey(workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish projects access change: %w", err)
	}
	return nil
}

// clearGroupAccessCaches deletes, after the commit of a change, the
// cached memberships of the changed users on every project of the group,
// their projects lists and the project rows (counts, group). Nothing for
// a nil access (no change).
func (i *Instance) clearGroupAccessCaches(ctx context.Context, a *groupAccess) {
	if a == nil {
		return
	}
	keys := make([]string, 0, len(a.users)*(len(a.projects)+1)+len(a.projects))
	for _, user := range a.users {
		keys = append(keys, getUserProjectsCacheKey(user, a.workspace))
		for _, project := range a.projects {
			keys = append(keys, getProjectMemberInfosCacheKey(user, project))
		}
	}
	for _, project := range a.projects {
		keys = append(keys, getProjectIDCacheKey(project))
	}
	i.cache.DeleteMany(ctx, keys...)
}

// publishGroupProjectsLeft publishes what deleting a group did to its
// projects, now in no group: `project.updated` on each (`ProjectUpdated`
// for the other packages), also to the members who lost it, whose boards
// there are released, and the projects each member lost.
func (i *Instance) publishGroupProjectsLeft(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	a *groupAccess,
) error {
	lostBy := make(map[types.IDV7][]types.IDV7, len(a.projects))
	for _, user := range a.users {
		for _, project := range a.inherited[user] {
			if err := i.releaseMemberBoards(ctx, q, project, user); err != nil {
				return err
			}
			lostBy[project] = append(lostBy[project], user)
		}
	}
	for _, project := range a.projects {
		if err := i.publishProjectUpdatedMessage(ctx, tx, project, a.workspace); err != nil {
			return err
		}
		if err := i.publishFreshEvent(
			ctx,
			tx,
			project,
			EventProjectUpdated,
			eventData{},
			lostBy[project]...); err != nil {
			return err
		}
	}
	for _, user := range a.users {
		if err := i.publishAccessChanged(ctx, tx, a.workspace, user, nil, a.inherited[user]); err != nil {
			return err
		}
	}
	return nil
}
