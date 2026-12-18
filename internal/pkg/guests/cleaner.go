package guests

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
)

// cleanJob names the lock of the cleaner, so one server cleans at a time.
const cleanJob = "guests.cleaner"

// CleanupOnce deletes what is kept of people from outside the workspaces
// past the retention ([SettingsRetentionDays]): their invitations to pages
// over since, who no invitation names any more, and their answers to events over since, with the
// notifications naming them. Errors are logged and swallowed so the loop
// keeps running. Exported so tests can drive a single pass without the
// ticker.
func (i *Instance) CleanupOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, cleanerBatchTimeout)
	defer cancel()
	days, err := i.settings.GetUint16(ctx, SettingsCategory, SettingsRetentionDays)
	if err != nil || days == 0 {
		i.logger.Error("failed to read the retention of external people's data", zap.Error(err))
		return
	}
	before := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	var invitations, attendees, people int64
	if _, err = db.RunExclusive(ctx, i.db, cleanJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		var derr error
		if derr = q.DeleteOldGuestInvitationsSent(ctx); derr != nil {
			return derr
		}
		if derr = q.DeleteOldGuestMailsSent(ctx); derr != nil {
			return derr
		}
		if derr = q.CloseExternalAttendees(ctx); derr != nil {
			return derr
		}
		if derr = q.CloseEventGuestInvitations(ctx); derr != nil {
			return derr
		}
		if invitations, derr = q.DeleteGuestInvitationsBefore(ctx, before); derr != nil {
			return derr
		}
		if people, derr = q.DeleteGuestsWithoutInvitation(ctx); derr != nil {
			return derr
		}
		if derr = q.DeleteExpiredGuestSessions(ctx); derr != nil {
			return derr
		}
		attendees, derr = q.DeleteExternalAttendeesBefore(ctx, before)
		return derr
	}); err != nil {
		i.logger.Error("failed to clean external people's data", zap.Error(err))
		return
	}
	if invitations+attendees+people > 0 {
		InvitationsCleanedTotal.Add(float64(invitations), "invitations")
		InvitationsCleanedTotal.Add(float64(attendees), "attendees")
		InvitationsCleanedTotal.Add(float64(people), "guests")
		i.logger.Info("cleaned external people's data", zap.Int64("invitations", invitations),
			zap.Int64("attendees", attendees), zap.Int64("guests", people))
	}
}

// startCleaner runs the cleanup on a ticker until runningCtx is cancelled.
func (i *Instance) startCleaner() {
	i.cleanerTicker = time.NewTicker(cleanerInterval)
	go func() {
		for {
			select {
			case <-i.cleanerTicker.C:
				i.CleanupOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("guests cleaner started")
}

// stopCleaner halts the cleaner goroutine.
func (i *Instance) stopCleaner() {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}
