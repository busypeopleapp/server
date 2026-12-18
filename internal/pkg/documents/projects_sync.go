package documents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// handlerProjectFolders names the handlers keeping project folders in
// sync with projects.
const handlerProjectFolders = "documents_project_folders"

// SyncProjectFolder creates the folder of a project in `/projects` (and
// `/projects` itself when missing), or renames it after the project.
// Idempotent. The project lifecycle events run it.
func (i *Instance) SyncProjectFolder(ctx context.Context, project types.IDV7, tx ...pgx.Tx) error {
	p, err := i.projects.Get(ctx, project, tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return nil
	}
	if err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	folder, err := q.SelectProjectFolder(ctx, project)
	switch {
	case err == nil && folder.Name != p.Name():
		if _, err = q.RenameFolder(ctx, &repository.RenameFolderParams{
			ID: folder.ID, Workspace: folder.Workspace, Name: p.Name(),
		}); err != nil {
			i.logger.Warn("failed to rename project folder", zap.Error(err))
			return db.Error(err)
		}
		if err = i.live(ctx, tx[0], folder.Workspace, EventFolderRenamed,
			folderEvent(folder.ID, folder.Parent)); err != nil {
			return err
		}
	case err == nil:
	case db.IsErrNotFound(err):
		if err = i.createProjectFolder(ctx, q, tx[0], p); err != nil {
			return err
		}
	default:
		i.logger.Warn("failed to get project folder", zap.Error(err))
		return db.Error(err)
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// DropProjectFolder handles a deleted project: the pages homed in its
// folder (and subfolders) go to the trash, then the folder goes away.
// Pages homed elsewhere lose their link with the project, which the
// foreign keys drop.
func (i *Instance) DropProjectFolder(ctx context.Context, project types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	folder, err := q.SelectProjectFolder(ctx, project)
	if db.IsErrNotFound(err) {
		return db.CommitIfOwned(ctx, &ownTx)
	}
	if err != nil {
		i.logger.Warn("failed to get project folder", zap.Error(err))
		return db.Error(err)
	}
	if _, err = q.TrashProjectFolderDocuments(ctx, project); err != nil {
		i.logger.Warn("failed to trash project folder documents", zap.Error(err))
		return db.Error(err)
	}
	if err = q.DeleteFolder(ctx, folder.ID); err != nil {
		i.logger.Warn("failed to delete project folder", zap.Error(err))
		return db.Error(err)
	}
	if err = i.live(
		ctx,
		tx[0],
		folder.Workspace,
		EventFolderDeleted,
		folderEvent(folder.ID, folder.Parent),
	); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// createProjectFolder creates a project's folder, and `/projects` when
// missing. Both are restricted: `/projects` is viewed by the members of
// any project, a project's folder edited by its members and managed by its
// admins.
func (i *Instance) createProjectFolder(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	p projects.Project,
) error {
	root, err := q.SelectProjectsFolder(ctx, p.Workspace())
	created := db.IsErrNotFound(err)
	if created {
		root, err = q.InsertFolder(ctx, &repository.InsertFolderParams{
			Workspace:  p.Workspace(),
			Name:       string(FolderProjects),
			Rank:       "V",
			Restricted: true,
			System: repository.NullDocumentsFolderSystem{
				DocumentsFolderSystem: repository.DocumentsFolderSystemProjects, Valid: true,
			},
		})
	}
	if err != nil {
		i.logger.Warn("failed to get the projects folder", zap.Error(err))
		return db.Error(err)
	}
	if created {
		if err = i.live(
			ctx,
			tx,
			p.Workspace(),
			EventFolderCreated,
			folderEvent(root.ID, types.NullIDV7{}),
		); err != nil {
			return err
		}
	}
	parent := types.NewNullIDV7FromIDV7(&root.ID)
	rank, err := i.lastRank(ctx, q, p.Workspace(), parent)
	if err != nil {
		return err
	}
	id := p.ID()
	folder, err := q.InsertFolder(ctx, &repository.InsertFolderParams{
		Workspace:  p.Workspace(),
		Parent:     parent,
		Name:       p.Name(),
		Rank:       rank,
		Restricted: true,
		System: repository.NullDocumentsFolderSystem{
			DocumentsFolderSystem: repository.DocumentsFolderSystemProject, Valid: true,
		},
		Project: types.NewNullIDV7FromIDV7(&id),
	})
	if err != nil {
		i.logger.Warn("failed to create project folder", zap.Error(err))
		return db.Error(err)
	}
	if err = i.insertProjectFolderEntries(ctx, q, p.Workspace(), folder.ID, id); err != nil {
		return err
	}
	return i.live(ctx, tx, p.Workspace(), EventFolderCreated, folderEvent(folder.ID, parent))
}

// projectHandler handles a project event.
type projectHandler struct {
	msgType messages.Type
	handle  broker.MessageHandler
}

func (i *Instance) registerProjectHandlers() error {
	for _, h := range i.projectHandlers() {
		if err := i.broker.RegisterHandler(
			handlerProjectFolders,
			broker.ChannelNormal,
			h.msgType,
			h.handle,
		); err != nil {
			return fmt.Errorf("failed to register %s handler: %w", h.msgType, err)
		}
	}
	return nil
}

func (i *Instance) unregisterProjectHandlers() {
	for _, h := range i.projectHandlers() {
		i.broker.UnregisterHandler(handlerProjectFolders, broker.ChannelNormal, h.msgType)
	}
}

func (i *Instance) projectHandlers() []projectHandler {
	return []projectHandler{
		{messages.TypeProjectCreated, func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
			msg, err := messages.FromEnvelope[*messages.ProjectCreated](env)
			if err != nil {
				return err
			}
			return i.SyncProjectFolder(ctx, msg.ProjectID, tx)
		}},
		{messages.TypeProjectUpdated, func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
			msg, err := messages.FromEnvelope[*messages.ProjectUpdated](env)
			if err != nil {
				return err
			}
			return i.SyncProjectFolder(ctx, msg.ProjectID, tx)
		}},
		{messages.TypeProjectDeleted, func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
			msg, err := messages.FromEnvelope[*messages.ProjectDeleted](env)
			if err != nil {
				return err
			}
			return i.DropProjectFolder(ctx, msg.ProjectID, tx)
		}},
	}
}
