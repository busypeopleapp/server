package mailing

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wneessen/go-mail"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
)

// Instance is the mailing instance.
type Instance struct {
	broker Broker
	db     db.Handler
	client *mail.Client
	// dialErr is the error of the last connection to the SMTP server.
	dialErr      atomic.Pointer[string]
	logger       *zap.Logger
	mailerMtx    sync.RWMutex
	outboxTicker *time.Ticker
	settings     Settings
	stopCh       chan bool
	users        Users
	workspaces   Workspaces
}

// New creates a new mailing instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	broker Broker,
	settings Settings,
	users Users,
	workspaces Workspaces,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		broker:     broker,
		db:         db,
		logger:     log.ComponentLogger(logger, "mailing"),
		mailerMtx:  sync.RWMutex{},
		settings:   settings,
		stopCh:     make(chan bool, 1),
		users:      users,
		workspaces: workspaces,
	}
}

// Enabled tells if mailing is enabled.
func (i *Instance) Enabled(ctx context.Context) bool {
	enabled, err := i.settings.GetBool(ctx, settingsCategory, settingsEnabled)
	if err != nil {
		i.logger.Warn("failed to get mailing enabled setting", zap.Error(err))
		return false
	}
	return enabled
}
