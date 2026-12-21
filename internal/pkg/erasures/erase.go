package erasures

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
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

const (
	// eraseJob names the lock of the job, so one server erases at a time.
	eraseJob = "workspaces.erasures"
	// eraseBatch is how many erasures one run takes at most: the next run
	// takes the rest.
	eraseBatch = 10
)

// EraseOnce runs the erasures waiting, oldest first, each on its own: one
// failing is logged and left to the next run without holding back the
// others. Runs on one server at a time; returns how many it finished.
// Exported so tests can drive a run without the ticker.
func (i *Instance) EraseOnce(ctx context.Context) (int, error) {
	erased := 0
	_, err := db.RunExclusive(ctx, i.db, eraseJob, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := i.db.Write().GetRepository().WithTx(tx).SelectWorkspaceErasures(ctx, eraseBatch)
		if err != nil {
			i.logger.Warn("failed to list the erasures", zap.Error(err))
			return db.Error(err)
		}
		for _, r := range rows {
			if err = i.Erase(ctx, r.Workspace, r.User); err != nil {
				ErasuresFailedTotal.Inc()
				i.logger.Warn("failed to erase a member's data", zap.String("workspace", r.Workspace.String()),
					zap.String("user", r.User.String()), zap.Error(err))
				continue
			}
			erased++
		}
		return nil
	})
	return erased, err
}

// Erase erases a member's data from a workspace: first the files that go
// with them (their bytes too), then, in one transaction, every other row
// (deleted, tombstoned or anonymized, see README.md), the erasure row, and
// the `WorkspaceMemberErased` message. Every step is idempotent, so an
// erasure cut short is run again from the start. Runs outside the job's
// transaction (which only holds the lock).
func (i *Instance) Erase(ctx context.Context, workspace, user types.IDV7) error {
	repo := i.db.Write().GetRepository()
	ids, err := repo.SelectErasureFiles(ctx, &repository.SelectErasureFilesParams{Workspace: workspace, UserID: user})
	if err != nil {
		return db.Error(err)
	}
	for _, id := range ids {
		if err = i.files.Delete(ctx, id); err != nil && !errors.Is(err, files.ErrNoSuchFile) {
			return fmt.Errorf("failed to delete file %s: %w", id, err)
		}
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repo.WithTx(tx[0])

	changed := int64(0)
	for _, s := range steps {
		n, stepErr := s.run(ctx, q, workspace, user)
		if stepErr != nil {
			return fmt.Errorf("failed to erase %s: %w", s.name, db.Error(stepErr))
		}
		changed += n
	}
	if err = q.DeleteWorkspaceErasure(ctx, &repository.DeleteWorkspaceErasureParams{
		Workspace: workspace, UserID: user,
	}); err != nil {
		return db.Error(err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelChat,
		&messages.WorkspaceMemberErased{WorkspaceID: workspace, UserID: user},
		broker.WithTX(tx[0]), broker.WithRoutingKey(workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish workspace member erased message: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	ErasuresErasedTotal.Inc()
	i.logger.Info("erased a member's data", zap.String("workspace", workspace.String()),
		zap.String("user", user.String()), zap.Int("files", len(ids)), zap.Int64("rows", changed))
	return nil
}

// step is one erasure query, run with the workspace and the user.
type step struct {
	name string
	run  func(ctx context.Context, q *repository.Queries, workspace, user types.IDV7) (int64, error)
}

// steps are the erasure queries, in order: a message's or a comment's
// attachments go before it becomes a tombstone (which cuts its author), a
// task thread left empty before its comments are cut, files' uploader
// last (their own files were deleted first).
var steps = []step{
	{"chat events", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseChatEvents(ctx, &repository.EraseChatEventsParams{Workspace: w, UserID: u})
	}},
	{"chat messages contents", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseChatMessagesContents(ctx, &repository.EraseChatMessagesContentsParams{Workspace: w, UserID: u})
	}},
	{"chat messages", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseChatMessages(ctx, &repository.EraseChatMessagesParams{Workspace: w, UserID: u})
	}},
	{"chat mentions", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseChatMessagesMentions(ctx, &repository.EraseChatMessagesMentionsParams{Workspace: w, UserID: u})
	}},
	{"chat participation", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseChatParticipation(ctx, &repository.EraseChatParticipationParams{Workspace: w, UserID: u})
	}},
	{"chats", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.AnonymizeChats(ctx, &repository.AnonymizeChatsParams{Workspace: w, UserID: u})
	}},
	{"private pages", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.ErasePrivatePages(ctx, &repository.ErasePrivatePagesParams{Workspace: w, UserID: u})
	}},
	{"task threads", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseTaskThreads(ctx, &repository.EraseTaskThreadsParams{Workspace: w, UserID: u})
	}},
	{"comments bodies", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseCommentsBodies(ctx, &repository.EraseCommentsBodiesParams{Workspace: w, UserID: u})
	}},
	{"comments", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseComments(ctx, &repository.EraseCommentsParams{Workspace: w, UserID: u})
	}},
	{"pages personal data", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseDocumentsPersonal(ctx, &repository.EraseDocumentsPersonalParams{Workspace: w, UserID: u})
	}},
	{"pages", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.AnonymizeDocuments(ctx, &repository.AnonymizeDocumentsParams{Workspace: w, UserID: u})
	}},
	{"pages blocks", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.AnonymizeDocumentsBlocks(ctx, &repository.AnonymizeDocumentsBlocksParams{Workspace: w, UserID: u})
	}},
	{"pages versions", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.AnonymizeDocumentsVersions(ctx, &repository.AnonymizeDocumentsVersionsParams{Workspace: w, UserID: u})
	}},
	{"calendars", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseCalendars(ctx, &repository.EraseCalendarsParams{Workspace: w, UserID: u})
	}},
	{"guest invitations", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseGuestInvitations(ctx, &repository.EraseGuestInvitationsParams{Workspace: w, UserID: u})
	}},
	{"projects", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseProjects(ctx, &repository.EraseProjectsParams{Workspace: w, UserID: u})
	}},
	{"files uploader", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseFilesUploader(ctx, &repository.EraseFilesUploaderParams{Workspace: w, UserID: u})
	}},
	{"membership", func(ctx context.Context, q *repository.Queries, w, u types.IDV7) (int64, error) {
		return q.EraseMembership(ctx, &repository.EraseMembershipParams{Workspace: w, UserID: u})
	}},
}
