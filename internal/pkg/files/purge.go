package files

import (
	"context"
	"errors"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrWorkspaceFilesLeft is returned by DeleteWorkspaceFiles when files of
// the workspace are still listed but none could be read to be deleted: a
// later run deletes them.
var ErrWorkspaceFilesLeft = errors.New("files of the workspace are left")

// workspacePurgeBatch is how many files of a workspace DeleteWorkspaceFiles
// reads at a time.
const workspacePurgeBatch = 500

// DeleteWorkspaceFiles deletes every file of a workspace, with its
// renditions and their bytes, giving the storage counter back what they
// held: for the purge of a deleted workspace, before its row goes (the
// foreign key would drop the rows but leave the bytes and the counter
// behind). It returns how many it deleted.
//
// It stops at the first file it fails to delete, so a later run picks the
// rest up; a file deleted meanwhile is skipped.
func (i *Instance) DeleteWorkspaceFiles(ctx context.Context, workspace types.IDV7) (int, error) {
	deleted := 0
	for {
		// Read from the primary: a replica could still list the files
		// this loop just deleted.
		ids, err := i.db.Write().GetRepository().SelectWorkspaceFileIDs(ctx, &repository.SelectWorkspaceFileIDsParams{
			Workspace: workspace,
			Limit:     workspacePurgeBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list the files of a workspace", zap.String("workspace", workspace.String()),
				zap.Error(err))
			return deleted, db.Error(err)
		}
		if len(ids) == 0 {
			return deleted, nil
		}
		progress := 0
		for _, id := range ids {
			err = i.Delete(ctx, id)
			if errors.Is(err, ErrNoSuchFile) {
				continue
			}
			if err != nil {
				return deleted, err
			}
			progress++
		}
		if progress == 0 {
			// Every file listed was missing where Delete reads it (a
			// replica behind the primary): leave them to a later run
			// rather than list them again at once.
			return deleted, ErrWorkspaceFilesLeft
		}
		deleted += progress
	}
}
