package oauth

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// unusedClientAge is how long a client without any grant is kept: a
// registration (or a fetched metadata document) nobody approved.
const unusedClientAge = 24 * time.Hour

// CleanupOnce deletes the calls older than the retention, the expired
// tokens and the clients nobody granted for a day. Errors are logged and
// swallowed so the loop keeps running. Exported so tests can drive a
// single pass without the ticker.
func (i *Instance) CleanupOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, cleanerBatchTimeout)
	defer cancel()
	q := i.db.Write().GetRepository()

	if days, err := i.settings.GetUint16(ctx, SettingsCategory, SettingsCallsRetentionDays); err != nil {
		i.logger.Error("failed to read the oauth calls retention", zap.Error(err))
	} else if days > 0 {
		n, derr := q.DeleteOAuthCallsBefore(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour))
		i.logCleaned("oauth calls", "calls", n, derr)
	}
	n, err := q.DeleteExpiredOAuthTokens(ctx, time.Now())
	i.logCleaned("expired oauth tokens", "tokens", n, err)
	n, err = q.DeleteUnusedOAuthClients(ctx, time.Now().Add(-unusedClientAge))
	i.logCleaned("unused oauth clients", "clients", n, err)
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
	i.logger.Info("oauth cleaner started")
}

// stopCleaner halts the cleaner goroutine.
func (i *Instance) stopCleaner(_ context.Context) {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}

// logCleaned logs and counts one deletion of the cleanup.
func (i *Instance) logCleaned(what, label string, n int64, err error) {
	if err != nil {
		i.logger.Error("failed to clean "+what, zap.Error(err))
		return
	}
	if n > 0 {
		ServerCleanedTotal.Add(float64(n), label)
		i.logger.Info("cleaned "+what, zap.Int64("count", n))
	}
}
