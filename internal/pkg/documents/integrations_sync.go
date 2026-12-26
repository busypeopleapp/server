package documents

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrNoIntegrationFolder is returned for a member who is not the bot of an
// integration with a folder.
var ErrNoIntegrationFolder = errors.New("no integration folder")

// IntegrationFolder is what the folder of an integration follows.
type IntegrationFolder struct {
	Workspace   types.IDV7
	Integration types.IDV7
	// Bot is the integration's bot, which manages the folder.
	Bot types.IDV7
	// Name is the integration's name, which the folder takes.
	Name string
	// Create creates the folder when missing: the integration writes pages.
	Create bool
}

// SyncIntegrationFolder creates the folder of an integration in
// `/integrations` (and `/integrations` itself when missing), or renames it
// after the integration. Idempotent. The folder outlives the integration's
// removal, and is the same once it is added again.
func (i *Instance) SyncIntegrationFolder(ctx context.Context, f IntegrationFolder, tx ...pgx.Tx) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		folder, err := q.SelectIntegrationFolder(ctx, f.Integration)
		switch {
		case db.IsErrNotFound(err) && f.Create:
			return i.createIntegrationFolder(ctx, q, tx, f)
		case db.IsErrNotFound(err):
			return nil
		case err != nil:
			i.logger.Warn("failed to get an integration's folder", zap.Error(err))
			return db.Error(err)
		case folder.Name == f.Name:
			return nil
		}
		if _, err = q.RenameFolder(ctx, &repository.RenameFolderParams{
			ID: folder.ID, Workspace: folder.Workspace, Name: f.Name,
		}); err != nil {
			i.logger.Warn("failed to rename an integration's folder", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, folder.Workspace, EventFolderRenamed, folderEvent(folder.ID, folder.Parent))
	})
}

// BotFolder returns the folder of the integration a bot is, read on the
// primary: [ErrNoIntegrationFolder] for any other member, or without one.
func (i *Instance) BotFolder(ctx context.Context, workspace, bot types.IDV7) (Folder, error) {
	row, err := i.db.Write().GetRepository().SelectBotFolder(ctx, &repository.SelectBotFolderParams{
		Workspace: workspace, Bot: bot,
	})
	if db.IsErrNotFound(err) {
		return Folder{}, ErrNoIntegrationFolder
	}
	if err != nil {
		i.logger.Warn("failed to get a bot's folder", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	return folderFromDB(row, false), nil
}

// createIntegrationFolder creates an integration's folder, and
// `/integrations` when missing. Both are restricted: `/integrations` has no
// entry (only the workspace admins see it), and the integration's folder is
// managed by its bot.
func (i *Instance) createIntegrationFolder(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	f IntegrationFolder,
) error {
	rank, err := i.lastRank(ctx, q, f.Workspace, types.NullIDV7{})
	if err != nil {
		return err
	}
	root, err := q.UpsertIntegrationsFolder(ctx, &repository.UpsertIntegrationsFolderParams{
		Workspace: f.Workspace, Rank: rank,
	})
	if err != nil {
		i.logger.Warn("failed to get the integrations folder", zap.Error(err))
		return db.Error(err)
	}
	if root.Created {
		if err = i.live(ctx, tx, f.Workspace, EventFolderCreated, folderEvent(root.ID, types.NullIDV7{})); err != nil {
			return err
		}
	}
	parent := types.NewNullIDV7FromIDV7(&root.ID)
	if rank, err = i.lastRank(ctx, q, f.Workspace, parent); err != nil {
		return err
	}
	folder, err := q.InsertIntegrationFolder(ctx, &repository.InsertIntegrationFolderParams{
		Workspace: f.Workspace, Parent: root.ID, Name: f.Name, Rank: rank, Integration: f.Integration,
	})
	if err != nil {
		i.logger.Warn("failed to create an integration's folder", zap.Error(err))
		return db.Error(err)
	}
	if err = i.insertEntry(ctx, q, f.Workspace, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&folder.ID), NewEntry{
		Principal: PrincipalUser, ID: types.NewNullIDV7FromIDV7(&f.Bot), Level: LevelManage,
	}, SourceSystem, nil); err != nil {
		return err
	}
	return i.live(ctx, tx, f.Workspace, EventFolderCreated, folderEvent(folder.ID, parent))
}
