package callnodes

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

const (
	// AwayAfter is how old the previous check of the nodes is when the API
	// itself was away: nodes could not reach it, which does not make them
	// lost.
	AwayAfter = 90 * time.Second

	// healthLock names the lock of the checks of the nodes.
	healthLock = "callnodes.health"
)

// CheckNodesOnce notes which nodes are down, and since when. The calls of
// an SFU down for [LostAfter] end. The embedded SFU is forgotten then: it
// is no longer enabled. Runs on one server at a time. Exported so tests can
// drive a run without the ticker.
func (i *Instance) CheckNodesOnce(ctx context.Context) error {
	_, err := db.RunExclusive(ctx, i.db, healthLock, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		nodes, err := q.SelectConnectedCallNodesForUpdate(ctx)
		if err != nil {
			return db.Error(err)
		}
		now := time.Now()
		var previous time.Time
		for _, n := range nodes {
			if n.HealthCheckedAt.Valid && n.HealthCheckedAt.Time.After(previous) {
				previous = n.HealthCheckedAt.Time
			}
		}
		away := now.Sub(previous) > AwayAfter
		for _, n := range nodes {
			if err = i.checkNode(ctx, q, tx, n, now, away); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// checkNode checks one node. After the API was away, one that is down gets
// its whole delay again.
func (i *Instance) checkNode(
	ctx context.Context,
	q repository.Querier,
	tx pgx.Tx,
	n *repository.CallsNode,
	now time.Time,
	away bool,
) error {
	wasLost := n.DownSince.Valid && n.HealthCheckedAt.Valid &&
		n.HealthCheckedAt.Time.Sub(n.DownSince.Time) >= LostAfter
	switch {
	case healthOf(n, now) == HealthUp:
		n.DownSince = db.FromTimePTR(nil)
	case !n.DownSince.Valid, away && !wasLost:
		n.DownSince = db.FromTime(now)
	}
	if err := q.SetCallNodeHealth(ctx, &repository.SetCallNodeHealthParams{
		DownSince: n.DownSince, HealthCheckedAt: now, ID: n.ID,
	}); err != nil {
		return db.Error(err)
	}
	if healthOf(n, now) != HealthLost {
		return nil
	}
	// Again at each check, should a call still be there.
	calls, err := i.endCalls(ctx, q, tx, n.ID)
	if err != nil {
		return err
	}
	if !wasLost {
		NodesLostTotal.Inc(string(n.Kind))
		NodesCallsEndedTotal.Add(float64(calls))
		i.logger.Error("a call node is lost: its calls end", zap.Stringer("node", n.ID), zap.String("name", n.Name),
			zap.Time("down_since", n.DownSince.Time), zap.Int("calls", calls))
	}
	if !n.Embedded {
		return nil
	}
	if err = q.DeleteCallNode(ctx, n.ID); err != nil {
		return db.Error(err)
	}
	return i.publishChange(ctx, tx)
}
