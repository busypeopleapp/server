package changes

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// Record stores the live change a broker message carries, if any, in the
// message's transaction (nil: on its own): once for its workspace, or once
// per user told. An erased member's names, stored with their updates in
// the workspace, are deleted. It is the broker's [broker.Recorder].
func (i *Instance) Record(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	c, ok, err := realtime.ChangeFromEnvelope(env)
	if err != nil {
		// Its sockets can't read it either: not a reason to fail the change.
		i.logger.Warn("failed to read a live change", zap.String("message_type", env.Type.String()), zap.Error(err))
		return nil
	}
	if !ok {
		return nil
	}
	audiences := c.Users
	if c.Everyone {
		audiences = []types.IDV7{*c.Frame.Workspace}
	}
	if len(audiences) == 0 {
		return nil
	}
	var txs []pgx.Tx
	if tx != nil {
		txs = append(txs, tx)
	}
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...)
	if env.Type == messages.TypeWorkspaceMemberErased {
		if err = forgetMember(ctx, q, env); err != nil {
			return err
		}
	}
	n, err := q.InsertRealtimeChanges(ctx, &repository.InsertRealtimeChangesParams{
		ID:          env.ID,
		Workspace:   types.NewNullIDV7FromIDV7(c.Frame.Workspace),
		Frame:       c.Frame.Type,
		Data:        c.Frame.Data,
		ContentHash: contentHash(c.Frame),
		Audiences:   audiences,
	})
	if err != nil {
		return fmt.Errorf("failed to store a live change: %w", err)
	}
	ChangesRecordedTotal.Add(float64(n), c.Frame.Type)
	return nil
}

// forgetMember deletes the stored updates of an erased member, which carry
// their names.
func forgetMember(ctx context.Context, q repository.TXQuerier, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceMemberErased](env)
	if err != nil {
		return err
	}
	if _, err = q.DeleteRealtimeMemberChanges(ctx, &repository.DeleteRealtimeMemberChangesParams{
		Workspace: msg.WorkspaceID, Frame: realtime.FrameMemberUpdated, Member: msg.UserID,
	}); err != nil {
		return fmt.Errorf("failed to delete an erased member's live changes: %w", err)
	}
	return nil
}

// contentHash is the same for two frames saying the same, whatever their
// ids.
func contentHash(f realtime.Frame) []byte {
	h := sha256.New()
	h.Write([]byte(f.Type))
	h.Write([]byte{0})
	if f.Workspace != nil {
		h.Write([]byte(f.Workspace.String()))
	}
	h.Write([]byte{0})
	h.Write(f.Data)
	return h.Sum(nil)
}
