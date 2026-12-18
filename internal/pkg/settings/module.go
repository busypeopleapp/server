// Package settings contains the settings module.
package settings

import (
	"encoding/base64"
	"os"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
)

var (
	// DomainID is the domain identifier for the settings module.
	DomainID         = "settings"
	settingsCacheTTL = time.Minute
)

// Module is the fx module for the settings.
var Module = fx.Module("settings",
	fx.Provide(newSensitiveKey),
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*adminlogs.Instance), new(*broker.Instance)),
	)),
	fx.Invoke(func(*Instance) {}),
)

// SensitiveKey is the 32-byte key used to encrypt sensitive settings values.
type SensitiveKey []byte

// Instance is the concrete implementation of the settings handler.
type Instance struct {
	adminLogs    AdminLogs
	broker       Broker
	db           db.Handler
	logger       *zap.Logger
	sensitiveKey []byte
	store        cachestore.Storer
}

// New creates a new settings handler from the provided dependencies. Bridged
// (fx.From) params come first so the annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	broker Broker,
	sensitiveKey SensitiveKey,
	db db.Handler,
	store cachestore.Storer,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs:    adminLogs,
		broker:       broker,
		db:           db,
		logger:       log.ComponentLogger(logger, "settings"),
		sensitiveKey: sensitiveKey,
		store:        store,
	}
}

// newSensitiveKey reads and validates the SETTINGS_KEY environment variable.
func newSensitiveKey(logger *zap.Logger) SensitiveKey {
	key := os.Getenv("SETTINGS_KEY")
	if key == "" {
		logger.Fatal("SETTINGS_KEY must be set")
	}
	bKey, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		logger.Fatal("SETTINGS_KEY must be a valid base 64", zap.Error(err))
	}
	if len(bKey) != 32 {
		logger.Fatal("SETTINGS_KEY must be 32 bytes long (256 bits)", zap.Int("length", len(bKey)))
	}
	return bKey
}

func getSettingCacheKey(category, key Key) string {
	return "settings:" + string(FullKey(category, key))
}
