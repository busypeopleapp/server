package chats

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// HandleCallDeviceLeft makes a device the SFU lost for good (its socket
// dropped and it did not come back in time) leave its call, as if it had
// left itself. A call or membership gone meanwhile leaves nothing to do;
// only database errors retry.
func (i *Instance) HandleCallDeviceLeft(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallDeviceLeft](env)
	if err != nil {
		return err
	}
	if msg.Guest {
		return i.LeaveCallAsGuest(ctx, msg.WorkspaceID, msg.CallID, msg.UserID, msg.Device, tx)
	}
	if msg.ChatID.Zero() {
		return i.leaveEventCallByID(ctx, tx, msg.WorkspaceID, msg.CallID, msg.UserID, msg.Device)
	}
	err = i.LeaveCall(ctx, msg.WorkspaceID, msg.ChatID, msg.CallID, msg.Device, Actor{User: msg.UserID}, tx)
	if errors.Is(err, db.ErrDB) {
		return err
	}
	if err != nil {
		i.logger.Info("a device the SFU lost could not leave its call", zap.Error(err),
			zap.Stringer("call", msg.CallID), zap.Stringer("user", msg.UserID))
	}
	return nil
}

// HandleCallQuotaReached ends a call whose room the SFU ended as the
// workspace ran out of its monthly call hours (`quota`). A call ended
// meanwhile is left as it is; only database errors retry.
func (i *Instance) HandleCallQuotaReached(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallQuotaReached](env)
	if err != nil {
		return err
	}
	var txs []pgx.Tx
	if tx != nil {
		txs = []pgx.Tx{tx}
	}
	err = i.endCallBySystem(ctx, txs, msg.WorkspaceID, msg.CallID, repository.ChatCallEndQuota)
	if errors.Is(err, db.ErrDB) {
		return err
	}
	if err != nil {
		i.logger.Info("a call out of call hours could not end", zap.Error(err), zap.Stringer("call", msg.CallID))
	}
	return nil
}

// HandleCallNodeLost ends a call whose SFU is gone (`empty`), as if everyone
// had left it. Only database errors retry.
func (i *Instance) HandleCallNodeLost(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallNodeLost](env)
	if err != nil {
		return err
	}
	var txs []pgx.Tx
	if tx != nil {
		txs = []pgx.Tx{tx}
	}
	err = i.endCallBySystem(ctx, txs, msg.WorkspaceID, msg.CallID, repository.ChatCallEndEmpty)
	if errors.Is(err, db.ErrDB) {
		return err
	}
	if err != nil {
		i.logger.Info("a call without media server could not end", zap.Error(err), zap.Stringer("call", msg.CallID))
	}
	return nil
}

const (
	handlerCallDeviceLeft   = "chats_call_device_left"
	handlerCallQuotaReached = "chats_call_quota_reached"
	handlerCallNodeLost     = "chats_call_node_lost"
	handlerCallBotState     = "chats_call_bot_state"
	handlerCallAudioRefused = "chats_call_audio_refused"
)
