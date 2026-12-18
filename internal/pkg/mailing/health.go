package mailing

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/health"
)

// CheckHealth checks the mail delivery, see [EvaluateHealth]. It is green
// when mailing is disabled.
func (i *Instance) CheckHealth(ctx context.Context, maxAge time.Duration) health.Result {
	if !i.Enabled(ctx) {
		return health.Green(map[string]any{"enabled": false})
	}

	i.mailerMtx.RLock()
	ready := i.client != nil
	i.mailerMtx.RUnlock()

	backlog, err := i.db.Read().GetRepository().SelectMailsBacklog(ctx)
	return EvaluateHealth(ready, i.lastDialError(), backlog, err, maxAge)
}

// EvaluateHealth tells the mail delivery's health from whether the mailer
// is configured, the error of its last connection to the SMTP server
// (empty when it succeeded), and the mail outbox's backlog (or the error
// reading it). Mails are late when the oldest waits for maxAge. They wait
// in the outbox until they can be sent, so the server still serves its
// requests: it is yellow at worst.
func EvaluateHealth(
	ready bool,
	dialErr string,
	backlog *repository.SelectMailsBacklogRow,
	backlogErr error,
	maxAge time.Duration,
) health.Result {
	details := map[string]any{}
	if backlog != nil {
		details["pending"] = backlog.Pending
		details["oldest_pending_seconds"] = backlog.OldestSeconds
		details["expired_last_hour"] = backlog.ExpiredLastHour
	}
	if backlogErr != nil {
		details["outbox_error"] = backlogErr.Error()
	}
	if dialErr != "" {
		details["smtp_error"] = dialErr
	}

	switch {
	case !ready:
		return health.Yellow("the mailer is not configured: mails are not sent", details)
	case dialErr != "":
		return health.Yellow("the SMTP server could not be reached: mails wait", details)
	case backlogErr != nil || backlog == nil:
		return health.Yellow("the mail outbox cannot be read", details)
	case backlog.OldestSeconds >= maxAge.Seconds():
		return health.Yellow("mails are late", details)
	default:
		return health.Green(details)
	}
}

// recordDial keeps the outcome of the last connection to the SMTP server,
// for the health check.
func (i *Instance) recordDial(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	i.dialErr.Store(&msg)
}

// lastDialError is the error of the last connection to the SMTP server,
// empty when it succeeded or none was made yet.
func (i *Instance) lastDialError() string {
	if msg := i.dialErr.Load(); msg != nil {
		return *msg
	}
	return ""
}

// newHealthCheck registers the mail delivery's health check.
func newHealthCheck(i *Instance, settings HealthSettings) health.Check {
	return health.Check{Name: "mailing", Func: func(ctx context.Context) health.Result {
		return i.CheckHealth(ctx, settings.MailsMaxAge(ctx))
	}}
}
