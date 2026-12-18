package broker

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/health"
)

// CheckHealth checks the broker's connection and its outbox, see
// [EvaluateHealth].
func (b *Instance) CheckHealth(ctx context.Context, outboxMaxAge time.Duration) health.Result {
	connected := b.driver != nil && b.driver.Connected()
	backlog, err := b.db.Write().GetRepository().SelectOutboxBacklog(ctx)
	return EvaluateHealth(connected, backlog, err, outboxMaxAge)
}

// EvaluateHealth tells the broker's health from its connection and its
// outbox's backlog (or the error reading it). The outbox is late when its
// oldest message is outboxMaxAge old. Messages are written to the outbox
// first, so a broker that is down only delays them while the outbox works:
//
//	connection  outbox                          status
//	up          read, oldest under the max age  green
//	up          late, or unreadable             yellow
//	down        read, oldest under the max age  yellow
//	down        late, or unreadable             red
func EvaluateHealth(
	connected bool,
	backlog *repository.SelectOutboxBacklogRow,
	backlogErr error,
	outboxMaxAge time.Duration,
) health.Result {
	details := map[string]any{"connected": connected}
	outboxOK := false
	why := ""
	switch {
	case backlogErr != nil:
		details["outbox_error"] = backlogErr.Error()
		why = "the outbox cannot be read"
	case backlog == nil:
		why = "the outbox cannot be read"
	default:
		details["outbox_pending"] = backlog.Pending
		details["outbox_oldest_seconds"] = backlog.OldestSeconds
		if backlog.OldestSeconds >= outboxMaxAge.Seconds() {
			why = "the outbox is late"
		} else {
			outboxOK = true
		}
	}

	switch {
	case connected && outboxOK:
		return health.Green(details)
	case connected:
		return health.Yellow(why, details)
	case outboxOK:
		return health.Yellow("the broker is disconnected, messages wait in the outbox", details)
	default:
		return health.Red("the broker is disconnected and "+why, details)
	}
}

// newHealthCheck registers the broker's health check.
func newHealthCheck(b *Instance, settings HealthSettings) health.Check {
	return health.Check{Name: "broker", Func: func(ctx context.Context) health.Result {
		return b.CheckHealth(ctx, settings.OutboxMaxAge(ctx))
	}}
}
