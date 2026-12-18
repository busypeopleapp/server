package projects

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Delete deletes a project, publishes a ProjectDeleted broker message and
// records an admin log entry — all within a single transaction. On success
// the project cache is invalidated. The CASCADE on users_projects.project
// removes any membership rows automatically.
func (i *Instance) Delete(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	p, err := q.SelectProjectByID(ctx, id)
	if err != nil {
		if db.IsErrNotFound(err) {
			return ErrNoSuchProject
		}
		i.logger.Warn("failed to load project for delete", zap.Error(err))
		return db.Error(err)
	}

	// Before the deletion: a private project's audience goes with it.
	if err = i.publishFreshEvent(ctx, tx[0], id, EventProjectDeleted, eventData{}); err != nil {
		return err
	}
	if err = q.DeleteProject(ctx, id); err != nil {
		i.logger.Warn("failed to delete project", zap.Error(err))
		return db.Error(err)
	}

	if err = i.publishProjectDeleted(ctx, tx[0], p.Project.ID, p.Project.Workspace); err != nil {
		return err
	}

	if err = i.logProjectDeleted(ctx, tx[0], p.Project.ID, admin); err != nil {
		return err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	ProjectsDeletedTotal.Inc()

	i.cache.Delete(ctx, getProjectIDCacheKey(id))
	return nil
}

func (i *Instance) publishProjectDeleted(ctx context.Context, tx pgx.Tx, project, workspace types.IDV7) error {
	if _, err := i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewProjectDeleted(project, workspace),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish project deleted message: %w", err)
	}
	return nil
}

func (i *Instance) logProjectDeleted(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	admin *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      repository.AdminLogActionDelete,
		SubjectType: repository.AdminLogSubjectTypeProject,
		SubjectID:   id.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
