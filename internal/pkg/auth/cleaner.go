package auth

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/metrics"
)

//nolint:gocognit // Verbose but not complex
func (i *I) startCleaner() {
	i.cleanerTicker = time.NewTicker(time.Minute)

	go func() {
		for {
			select {
			case <-i.cleanerTicker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 59*time.Second)

				count, err := i.db.Write().GetRepository().DeleteOTTsExpired(ctx, 1000)
				if err != nil {
					i.logger.Error("failed to clean expired one time tokens", zap.Error(err))
					cancel()
					continue
				}
				if count > 0 {
					i.logger.Debug("cleaned expired one time tokens", zap.Int64("count", count))
				}

				count, err = i.db.Write().GetRepository().DeleteSessionsExpired(ctx, 1000)
				if err != nil {
					i.logger.Error("failed to clean expired sessions", zap.Error(err))
					cancel()
					continue
				}
				if count > 0 {
					SessionsEndedTotal.Add(float64(count), "expired")
					i.logger.Debug("cleaned expired sessions", zap.Int64("count", count))
				}

				cancel()
			case <-i.stop:
				return
			}
		}
	}()
}

func (i *I) stopCleaner(ctx context.Context) {
	i.cleanerTicker.Stop()
	select {
	case i.stop <- true:
		return
	case <-ctx.Done():
		return
	}
}

// startMetrics sets how the gauges of the sessions are read.
func (i *I) startMetrics() {
	active := metrics.NewCache("the active sessions", i.logger, func(ctx context.Context) (int64, error) {
		return i.db.Read().GetRepository().SelectSessionsActiveCount(ctx)
	})
	SessionsActive.Use(func() float64 { return float64(active.Get()) })
}
