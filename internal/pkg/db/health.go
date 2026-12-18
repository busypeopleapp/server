package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"busypeople.tech/server/internal/pkg/health"
)

// HealthLimits are the durations the database's health check uses, from
// the health settings.
type HealthLimits struct {
	// PingTimeout is how long a ping may take before the database is
	// considered down, or saturated when its pool has no free connection.
	PingTimeout time.Duration
	// SlowPing is the ping latency past which the database is yellow.
	SlowPing time.Duration
	// BusyPool is the share of a pool's connections in use, from 0 to 1,
	// past which the database is yellow.
	BusyPool float64
}

// CheckHealth pings the read and the write databases. It is red when either
// does not answer, yellow when either answers slowly or has its pool nearly
// full, or when a ping times out on a full pool: the database is overloaded
// rather than down.
func (d *DB) CheckHealth(ctx context.Context, limits HealthLimits) health.Result {
	read := checkConn(ctx, d.Read().GetConn(), limits)
	write := checkConn(ctx, d.Write().GetConn(), limits)
	details := map[string]any{"read": read.details, "write": write.details}

	switch {
	case read.status == health.StatusRed && write.status == health.StatusRed:
		return health.Red("the read and write databases are down", details)
	case read.status == health.StatusRed:
		return health.Red("the read database is down", details)
	case write.status == health.StatusRed:
		return health.Red("the write database is down", details)
	case read.status == health.StatusYellow:
		return health.Yellow("the read database "+read.why, details)
	case write.status == health.StatusYellow:
		return health.Yellow("the write database "+write.why, details)
	default:
		return health.Green(details)
	}
}

// connHealth is the health of one connection pool.
type connHealth struct {
	status  health.Status
	why     string
	details map[string]any
}

// poolStatter is a connection pool that reports its usage, as pgxpool does.
type poolStatter interface {
	Stat() *pgxpool.Stat
}

// checkConn pings a connection pool and reads its usage.
func checkConn(ctx context.Context, conn Querier, limits HealthLimits) connHealth {
	res := connHealth{status: health.StatusGreen, details: map[string]any{}}

	usage := -1.0
	if p, ok := conn.(poolStatter); ok {
		if stat := p.Stat(); stat != nil && stat.MaxConns() > 0 {
			usage = float64(stat.AcquiredConns()) / float64(stat.MaxConns())
			res.details["pool_acquired"] = stat.AcquiredConns()
			res.details["pool_max"] = stat.MaxConns()
		}
	}

	pingCtx, cancel := context.WithTimeout(ctx, limits.PingTimeout)
	defer cancel()
	start := time.Now()
	_, err := conn.Exec(pingCtx, "SELECT 1")
	latency := time.Since(start)
	res.details["latency_ms"] = latency.Milliseconds()

	switch {
	case err != nil && errors.Is(err, context.DeadlineExceeded) && usage >= 1:
		res.status, res.why = health.StatusYellow, "is saturated: no free connection"
	case err != nil:
		res.status, res.why = health.StatusRed, "is down"
		res.details["error"] = err.Error()
	case usage >= limits.BusyPool:
		res.status, res.why = health.StatusYellow, "is busy: its pool is nearly full"
	case latency >= limits.SlowPing:
		res.status, res.why = health.StatusYellow, "is slow to answer"
	}
	return res
}

// newHealthCheck registers the database's health check.
func newHealthCheck(d *DB, settings HealthSettings) health.Check {
	return health.Check{Name: "db", Func: func(ctx context.Context) health.Result {
		return d.CheckHealth(ctx, HealthLimits{
			PingTimeout: settings.DBPingTimeout(ctx),
			SlowPing:    settings.DBSlowPing(ctx),
			BusyPool:    settings.DBBusyPool(ctx),
		})
	}}
}
