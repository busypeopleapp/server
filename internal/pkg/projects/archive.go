package projects

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrProjectArchived is returned when changing an archived project, or
// anything in it: an archived project is read-only until unarchived.
var ErrProjectArchived = errors.New("project is archived")

// SetArchived archives or unarchives a project. An archived project is
// read-only: its tasks, statuses, boards, milestones, sprints, labels,
// members and settings cannot change, and the documents in its folder
// are read-only too; it can still be read and deleted. Archiving an
// archived project keeps its first archiving date. Archiving removes the
// project from everyone's favorites; unarchiving does not bring them back.
// Publishes ProjectUpdated, a project.archived or project.unarchived live event and
// an admin log entry, in one transaction, then clears the project and its
// members' project lists from the cache.
func (i *Instance) SetArchived(
	ctx context.Context,
	id types.IDV7,
	archived bool,
	admin *types.IDV7,
	tx ...pgx.Tx,
) (Project, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	ownsTx := ownTx != nil
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	updated, err := q.SetProjectArchived(ctx, &repository.SetProjectArchivedParams{ID: id, Archived: archived})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchProject
	}
	if err != nil {
		i.logger.Warn("failed to archive project", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}

	// Each member's cached project list carries the archived state.
	members, err := q.SelectProjectMemberIDs(ctx, id)
	if err != nil {
		i.logger.Warn("failed to list project members", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}

	if archived {
		if err = q.DeleteProjectFavorites(ctx, id); err != nil {
			i.logger.Warn("failed to delete the favorites of a project", zap.String("id", id.String()), zap.Error(err))
			return nil, db.Error(err)
		}
	}

	if err = i.publishProjectArchived(ctx, tx[0], updated, archived); err != nil {
		return nil, err
	}
	if err = i.logProjectUpdated(ctx, tx[0], updated.ID, admin); err != nil {
		return nil, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}

	i.cache.Delete(ctx, getProjectIDCacheKey(updated.ID))
	for _, member := range members {
		i.cache.Delete(ctx, getUserProjectsCacheKey(member, updated.Workspace))
	}
	if archived {
		ProjectsArchivedTotal.Inc()
	}

	getTx := tx
	if ownsTx {
		getTx = nil
	}
	return i.Get(ctx, id, getTx...)
}

// publishProjectArchived tells the other packages (ProjectUpdated, which
// carries the archived state through a fresh read) and the open clients.
func (i *Instance) publishProjectArchived(
	ctx context.Context,
	tx pgx.Tx,
	p *repository.Project,
	archived bool,
) error {
	if err := i.publishProjectUpdatedMessage(ctx, tx, p.ID, p.Workspace); err != nil {
		return err
	}
	eventType := EventProjectUnarchived
	if archived {
		eventType = EventProjectArchived
	}
	return i.publishFreshEvent(ctx, tx, p.ID, eventType, eventData{})
}
