package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrProjectNotInGroup is returned when switching the inheritance of the
// statuses of a project in no group.
var ErrProjectNotInGroup = errors.New("the project is in no project group")

// Values of the `switch` of an inheritance switch's activity.
const (
	// SwitchInherit is a switch to the group's statuses.
	SwitchInherit = "inherit"
	// SwitchOwn is a switch to statuses of the project's own.
	SwitchOwn = "own"
)

// SwitchStatusesParams are the parameters of
// [Instance.SwitchStatusesInheritance].
type SwitchStatusesParams struct {
	// Inherit switches to the group's statuses (a change of set), or,
	// false, to statuses of the project's own (a copy of the group's).
	Inherit bool
	// Actor switches: an admin of the project and of its group, or a
	// workspace admin.
	Actor Actor
	// DryRun only checks and previews the switch: nothing changes.
	DryRun bool
}

// SwitchStatusesInheritance switches whether a project in a group uses
// its group's statuses, in one transaction. Switching them off gives
// the project a copy of the group's statuses and their logic, its tasks
// and boards moved to the copies; switching them on is a change of set:
// its statuses go, its tasks in one of them back to todo, its boards
// naming them show every status. It returns what the switch does, and
// with `DryRun` only that; nil when the project already is as asked.
//
// Errors: [ErrNoSuchProject], [ErrProjectNotInGroup], [ErrNotProjectAdmin]
// or [ErrNotGroupAdmin] when the actor may not switch, and
// [ErrProjectArchived].
//
// The switch publishes `ProjectUpdated`, the `project.updated` and
// `statuses.changed` live events and a `TaskUpdated` per task whose
// status changed; it records a `project_group` activity and an admin log
// entry.
func (i *Instance) SwitchStatusesInheritance(
	ctx context.Context,
	project types.IDV7,
	params SwitchStatusesParams,
	tx ...pgx.Tx,
) (*StatusesChange, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	m, err := i.lockMove(ctx, q, project, nil)
	if err != nil {
		return nil, err
	}
	if m.from == nil {
		return nil, ErrProjectNotInGroup
	}
	if err = i.requireMover(ctx, q, m, params.Actor, tx...); err != nil {
		return nil, err
	}
	if m.archived {
		return nil, ErrProjectArchived
	}
	if m.inherits == params.Inherit {
		return nil, nil //nolint:nilnil // Already as asked.
	}
	change := &StatusesChange{Kind: StatusesCopied}
	if params.Inherit {
		if change, err = i.planStatusesReplace(ctx, q, project); err != nil {
			return nil, err
		}
	}
	if params.DryRun {
		return change, nil
	}

	if params.Inherit {
		err = i.replaceStatuses(ctx, q, tx[0], project)
	} else {
		err = i.copyStatuses(ctx, q, tx[0], project, *m.from)
	}
	if err != nil {
		return nil, err
	}
	if err = q.SetProjectStatusesFromGroup(ctx, &repository.SetProjectStatusesFromGroupParams{
		ID: project, Inherit: params.Inherit,
	}); err != nil {
		i.logger.Warn("failed to switch the inheritance of a project's statuses", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = i.publishProjectUpdated(ctx, tx[0], project, m.workspace); err != nil {
		return nil, err
	}
	if err = i.recordSwitchActivity(ctx, tx[0], m, params, change); err != nil {
		return nil, err
	}
	if err = i.logProjectUpdated(ctx, tx[0], project, &params.Actor.User); err != nil {
		return nil, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	i.cache.Delete(ctx, getProjectIDCacheKey(project))
	return change, nil
}

// CanSwitchStatuses tells whether `actor` may switch the inheritance of
// the project's statuses: it is in a group, and the actor is a workspace
// admin or an admin of the project and of its group.
func (i *Instance) CanSwitchStatuses(ctx context.Context, p Project, actor Actor, tx ...pgx.Tx) (bool, error) {
	group := p.Group()
	if group == nil {
		return false, nil
	}
	if wsAdmin, err := actor.workspaceAdmin(ctx); err != nil || wsAdmin {
		return wsAdmin, err
	}
	if admin, err := p.IsAdmin(ctx, actor.User, tx...); err != nil || !admin {
		return false, err
	}
	role, err := i.GroupRole(ctx, *group, actor.User, tx...)
	return role == GroupRoleAdmin, err
}

// switchActivityDetails are the details of an inheritance switch's
// activity.
type switchActivityDetails struct {
	Switch   string                 `json:"switch"`
	Group    moveGroupRef           `json:"group"`
	Statuses *statusesChangeDetails `json:"statuses"`
}

// recordSwitchActivity records the `project_group` activity of an
// inheritance switch, its subject the project's group.
func (i *Instance) recordSwitchActivity(
	ctx context.Context,
	tx pgx.Tx,
	m *move,
	params SwitchStatusesParams,
	change *StatusesChange,
) error {
	details := switchActivityDetails{
		Switch:   SwitchOwn,
		Group:    moveGroupRef{ID: *m.from, Name: m.names[*m.from]},
		Statuses: change.details(),
	}
	if params.Inherit {
		details.Switch = SwitchInherit
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("failed to encode statuses switch activity: %w", err)
	}
	if _, err = i.RecordActivity(ctx, RecordActivityParams{
		User:      params.Actor.User,
		Project:   m.project,
		Subject:   repository.ProjectActivitySubjectProjectGroup,
		SubjectID: *m.from,
		Action:    repository.ProjectActivityActionUpdate,
		Details:   new(string(encoded)),
	}, tx); err != nil {
		return fmt.Errorf("failed to record statuses switch activity: %w", err)
	}
	return nil
}
