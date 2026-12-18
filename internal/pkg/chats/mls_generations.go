package chats

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Why an MLS group restarted, for the metrics.
const (
	restartIdentityChanged = "identity_changed"
	restartMemberLeft      = "member_left"
	restartStuck           = "stuck"
)

// restartStuckJob names the advisory lock of [Instance.RestartStuckGroups].
const restartStuckJob = "chats.mls_restart_stuck"

// RestartStuckGroups restarts, as [Instance.Leave] would, the MLS groups
// of private chats left with members but none active past epoch 0: chats
// stuck before generations existed, or whose last active member was
// deleted. Nobody is made active: the first pending member to commit at
// epoch 0 founds the new generation. It runs as the server starts, once
// across instances (an advisory lock), and is idempotent: a restarted
// group is at epoch 0.
func (i *Instance) RestartStuckGroups(ctx context.Context) (int, error) {
	restarted := 0
	_, err := db.RunExclusive(ctx, i.db, restartStuckJob, func(ctx context.Context, tx pgx.Tx) error {
		o, err := i.begin(ctx, []pgx.Tx{tx})
		if err != nil {
			return err
		}
		rows, err := o.q.SelectStuckPrivateChats(ctx)
		if err != nil {
			i.logger.Warn("failed to list stuck private chats", zap.Error(err))
			return db.Error(err)
		}
		for _, r := range rows {
			if err = i.restartStuck(ctx, o, r.Workspace, r.ID); err != nil {
				return err
			}
			restarted++
		}
		return o.commit(ctx)
	})
	return restarted, err
}

// mlsResetData is the data of an mls.reset event.
type mlsResetData struct {
	Generation int64 `json:"generation"`
}

// restartIfOrphaned restarts a private chat's MLS group in a new
// generation when it still has members but none is active: nobody can add
// devices to it any more. The new generation starts at epoch 0, as a new
// chat, without the previous one's commits and welcomes; messages keep
// theirs. `founders` become active: their clients found the new group.
// Without any, the first pending member to commit founds it (see
// [Instance.canFound]). `c` follows the restart.
func (i *Instance) restartIfOrphaned(
	ctx context.Context,
	o *op,
	c *Chat,
	founders []types.IDV7,
	reason string,
) error {
	if c.Visibility != repository.ChatVisibilityPrivate {
		return nil
	}
	counts, err := o.q.CountChatMLSMembers(ctx, &repository.CountChatMLSMembersParams{
		Workspace: c.Workspace, Chat: c.ID,
	})
	if err != nil {
		i.logger.Warn("failed to count chat members", zap.Error(err))
		return db.Error(err)
	}
	if counts.Members == 0 || counts.Active > 0 {
		return nil
	}
	generation, err := o.q.RestartChatMLSGroup(ctx, &repository.RestartChatMLSGroupParams{
		Workspace: c.Workspace, ID: c.ID,
	})
	if err != nil {
		i.logger.Warn("failed to restart MLS group", zap.Error(err))
		return db.Error(err)
	}
	c.MLSGeneration, c.MLSEpoch = new(generation), new(int64(0))
	if len(founders) > 0 {
		if _, err = o.q.ConfirmChatMembers(ctx, &repository.ConfirmChatMembersParams{
			Workspace: c.Workspace, Chat: c.ID, Users: founders,
		}); err != nil {
			i.logger.Warn("failed to confirm chat founders", zap.Error(err))
			return db.Error(err)
		}
	}
	if err = o.appendEvent(ctx, c.Workspace, c.ID, EventMLSReset, mlsResetData{Generation: generation},
		nil, nil); err != nil {
		return err
	}
	if err = o.postSystem(ctx, c, SystemData{Event: SystemEncryptionRestarted, Users: founders}); err != nil {
		return err
	}
	o.onCommit(func() { MlsRestartsTotal.Inc(reason) })
	return nil
}

// restartStuck locks a stuck private chat and restarts its MLS group,
// nobody made active.
func (i *Instance) restartStuck(ctx context.Context, o *op, workspace, chat types.IDV7) error {
	row, err := o.q.SelectChatForUpdate(ctx, &repository.SelectChatForUpdateParams{Workspace: workspace, ID: chat})
	if err != nil {
		i.logger.Warn("failed to lock chat", zap.Error(err))
		return db.Error(err)
	}
	c := chatFromDB(row)
	return i.restartIfOrphaned(ctx, o, &c, nil, restartStuck)
}
