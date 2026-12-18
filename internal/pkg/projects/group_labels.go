package projects

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// GroupLabelCategories are the label categories of a project group with
// their values, by priority then name, values by position. The caller
// checks the reader may read them ([Instance.GroupLabelsReadable]).
func (i *Instance) GroupLabelCategories(
	ctx context.Context,
	group types.IDV7,
	tx ...pgx.Tx,
) ([]labels.Category, error) {
	return i.labels.Categories(ctx, labels.GroupScope(group), tx...)
}

// GroupLabelsReadable checks `actor` may read the label categories of a
// group of `workspace`: its members, workspace admins, and anyone who
// sees one of its projects (an open group is seen by every member of its
// workspace). Else, as for a group of another workspace or a missing
// one, [ErrNoSuchGroup]. It returns the group's projects the actor sees
// that are not archived, which its counts are made of.
func (i *Instance) GroupLabelsReadable(
	ctx context.Context,
	workspace, group types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) ([]types.IDV7, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	ws, err := i.groupWorkspace(ctx, q, group)
	if err != nil {
		return nil, err
	}
	if ws != workspace {
		return nil, ErrNoSuchGroup
	}
	wsAdmin, err := actor.workspaceAdmin(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.SelectVisibleProjectGroupProjects(ctx, &repository.SelectVisibleProjectGroupProjectsParams{
		GroupID: group, CallerIsWsAdmin: wsAdmin, Caller: actor.User,
	})
	if err != nil {
		i.logger.Warn("failed to list the projects of a project group", zap.Error(err))
		return nil, db.Error(err)
	}
	open := make([]types.IDV7, 0, len(rows))
	for _, r := range rows {
		if !r.Archived {
			open = append(open, r.ID)
		}
	}
	if len(rows) > 0 {
		return open, nil
	}
	// No project seen: the group itself must be (open, or a member of it).
	if _, err = i.GetGroup(ctx, group, Actor{User: actor.User, Workspace: Admin(wsAdmin)}, tx...); err != nil {
		return nil, err
	}
	return open, nil
}

// GroupLabelCounts are the label counts of a group's categories over the
// tasks, not archived, of `projects` (those of the group a reader sees,
// see [Instance.GroupLabelsReadable]).
func (i *Instance) GroupLabelCounts(
	ctx context.Context,
	group types.IDV7,
	projects []types.IDV7,
	tx ...pgx.Tx,
) (labels.Counts, error) {
	return i.labels.GroupCounts(ctx, group, projects, tx...)
}

// CreateGroupLabelCategory creates a label category of a project group,
// shared by its projects. See [labels.Instance.CreateCategory]: its name
// and short name are unique across the group's categories and each of
// its projects'. The caller checks the actor may manage the group.
//
// A change of a group's labels publishes [EventLabelsChanged] to each
// project of the group and to the group's audience.
func (i *Instance) CreateGroupLabelCategory(
	ctx context.Context,
	group types.IDV7,
	params labels.CategoryParams,
	tx ...pgx.Tx,
) (labels.Category, error) {
	return withGroupLabelsChanged(ctx, i, group, tx, func(tx pgx.Tx) (labels.Category, error) {
		return i.labels.CreateCategory(ctx, labels.GroupScope(group), params, tx)
	})
}

// UpdateGroupLabelCategory updates a label category of a project group.
// See [labels.Instance.UpdateCategory].
func (i *Instance) UpdateGroupLabelCategory(
	ctx context.Context,
	group, id types.IDV7,
	update labels.CategoryUpdate,
	tx ...pgx.Tx,
) (labels.Category, error) {
	return withGroupLabelsChanged(ctx, i, group, tx, func(tx pgx.Tx) (labels.Category, error) {
		return i.labels.UpdateCategory(ctx, labels.GroupScope(group), id, update, tx)
	})
}

// DeleteGroupLabelCategory deletes a label category of a project group:
// the tasks of its projects lose its values, and their boards filtering
// on it lose it.
func (i *Instance) DeleteGroupLabelCategory(ctx context.Context, group, id types.IDV7, tx ...pgx.Tx) error {
	_, err := withGroupLabelsChanged(ctx, i, group, tx, func(tx pgx.Tx) (struct{}, error) {
		if err := i.labels.DeleteCategory(ctx, labels.GroupScope(group), id, tx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, i.dropLabelFromGroupBoards(ctx, tx, group, id)
	})
	return err
}

// CreateGroupLabelValue adds a value last in a label category of a
// project group. See [labels.Instance.CreateValue].
func (i *Instance) CreateGroupLabelValue(
	ctx context.Context,
	group, category types.IDV7,
	params labels.ValueParams,
	tx ...pgx.Tx,
) (labels.Value, error) {
	return withGroupLabelsChanged(ctx, i, group, tx, func(tx pgx.Tx) (labels.Value, error) {
		return i.labels.CreateValue(ctx, labels.GroupScope(group), category, params, tx)
	})
}

// UpdateGroupLabelValue updates, or moves, a label value of a project
// group. See [labels.Instance.UpdateValue].
func (i *Instance) UpdateGroupLabelValue(
	ctx context.Context,
	group, id types.IDV7,
	update labels.ValueUpdate,
	tx ...pgx.Tx,
) (labels.Value, error) {
	return withGroupLabelsChanged(ctx, i, group, tx, func(tx pgx.Tx) (labels.Value, error) {
		return i.labels.UpdateValue(ctx, labels.GroupScope(group), id, update, tx)
	})
}

// DeleteGroupLabelValue deletes a label value of a project group: the
// tasks of its projects lose it, and their boards filtering on it lose
// it.
func (i *Instance) DeleteGroupLabelValue(ctx context.Context, group, id types.IDV7, tx ...pgx.Tx) error {
	_, err := withGroupLabelsChanged(ctx, i, group, tx, func(tx pgx.Tx) (struct{}, error) {
		if err := i.labels.DeleteValue(ctx, labels.GroupScope(group), id, tx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, i.dropLabelFromGroupBoards(ctx, tx, group, id)
	})
	return err
}

// withGroupLabelsChanged runs a change of a group's labels in a
// transaction and publishes [EventLabelsChanged] to each project of the
// group and to the group's audience.
func withGroupLabelsChanged[T any](
	ctx context.Context,
	i *Instance,
	group types.IDV7,
	tx []pgx.Tx,
	change func(tx pgx.Tx) (T, error),
) (T, error) {
	var zero T
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return zero, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	out, err := change(tx[0])
	if err != nil {
		return zero, err
	}
	projects, err := i.groupProjects(ctx, tx[0], group)
	if err != nil {
		return zero, err
	}
	for _, p := range projects {
		if err = i.publishEvent(ctx, tx[0], p, EventLabelsChanged, eventData{}); err != nil {
			return zero, err
		}
	}
	if err = i.publishGroupEvent(ctx, tx[0], group, EventLabelsChanged, eventData{}); err != nil {
		return zero, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return zero, err
	}
	return out, nil
}

// dropLabelFromGroupBoards removes a deleted label category or value of
// a group from the filters of its projects' boards.
func (i *Instance) dropLabelFromGroupBoards(ctx context.Context, tx pgx.Tx, group, id types.IDV7) error {
	projects, err := i.groupProjects(ctx, tx, group)
	if err != nil {
		return err
	}
	for _, p := range projects {
		if err = i.dropLabelFromBoards(ctx, tx, p, id); err != nil {
			return err
		}
	}
	return nil
}

// groupProjects are the ids of every project of a group.
func (i *Instance) groupProjects(ctx context.Context, tx pgx.Tx, group types.IDV7) ([]types.IDV7, error) {
	projects, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx).
		SelectProjectGroupProjectIDs(ctx, group)
	if err != nil {
		i.logger.Warn("failed to list the projects of a project group", zap.Error(err))
		return nil, db.Error(err)
	}
	return projects, nil
}

// managedByGroupError is `err`, or for a [*labels.ManagedByGroupError] an
// [*InheritedError] naming the group.
func (i *Instance) managedByGroupError(ctx context.Context, err error) error {
	managed, ok := errors.AsType[*labels.ManagedByGroupError](err)
	if !ok {
		return err
	}
	refs, refErr := i.GroupRefs(ctx, []types.IDV7{managed.Group}, Actor{Workspace: Admin(true)})
	if refErr != nil {
		return refErr
	}
	ref, found := refs[managed.Group]
	if !found {
		ref = GroupRef{ID: managed.Group}
	}
	return &InheritedError{Err: labels.ErrCategoryManagedByGroup, Group: ref}
}
