package integrations

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// CheckSocket tells whether an integration's realtime socket may stay
// open (see [realtime.IntegrationChecker]): nil while the integration is
// in place, set up with the secret of `generation`, and the three
// switches are on. It answers [realtime.ErrIntegrationRevoked] when it was
// removed or its secret changed, [realtime.ErrIntegrationsOff] (wrapping
// the [UnavailableError]) when a switch is off. It reads the primary, so
// a change it is told about is never missed.
func (i *Instance) CheckSocket(ctx context.Context, workspace, id types.IDV7, generation int32) error {
	row, err := i.db.Write().GetRepository().SelectIntegration(ctx, &repository.SelectIntegrationParams{
		ID: id, Workspace: workspace,
	})
	if db.IsErrNotFound(err) {
		return realtime.ErrIntegrationRevoked
	}
	if err != nil {
		return db.Error(err)
	}
	if row.RemovedAt.Valid || row.State != stateActive || len(row.SecretHash) == 0 ||
		row.SecretGeneration != generation {
		return realtime.ErrIntegrationRevoked
	}
	if err = i.Availability(ctx, workspace); err != nil {
		if errors.Is(err, ErrUnavailable) {
			return fmt.Errorf("%w: %w", realtime.ErrIntegrationsOff, err)
		}
		return err
	}
	return nil
}

// announceEvent tells the instances holding realtime sockets of an
// integration that an event was stored for it, once tx commits.
func (i *Instance) announceEvent(ctx context.Context, tx pgx.Tx, in Integration, id types.IDV7) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelChat, &messages.IntegrationEventStored{
		WorkspaceID: in.Workspace, IntegrationID: in.ID, EventID: id,
	}, broker.WithTX(tx), broker.WithRoutingKey(in.Workspace.String())); err != nil {
		return fmt.Errorf("failed to announce an integration event: %w", err)
	}
	return nil
}

// registerRealtime lets realtime check the integrations' sockets.
func registerRealtime(rt Realtime, i *Instance) {
	rt.SetIntegrationChecker(i.CheckSocket)
}
