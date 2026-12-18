package log_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/log"
)

type (
	restThing struct{ logger *zap.Logger }
	sfuThing  struct{ logger *zap.Logger }
)

func TestServer(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	var rest *restThing
	var sfu *sfuThing
	fxtest.New(t,
		fx.NopLogger,
		fx.Provide(func() *zap.Logger { return zap.New(core) }),
		fx.Module("rest", log.Server(log.ServerREST),
			fx.Provide(func(l *zap.Logger) *restThing { return &restThing{logger: l} }),
		),
		fx.Module("sfu", log.Server(log.ServerSFU),
			// Built in its own scope, even though the SFU needs it.
			fx.Invoke(func(r *restThing, l *zap.Logger) { rest, sfu = r, &sfuThing{logger: l} }),
		),
	).RequireStart().RequireStop()

	rest.logger.Info("rest")
	sfu.logger.Info("sfu")

	entries := logs.All()
	require.Len(t, entries, 2)
	assert.Equal(t, map[string]any{log.FieldServer: log.ServerREST}, entries[0].ContextMap())
	assert.Equal(t, map[string]any{log.FieldServer: log.ServerSFU}, entries[1].ContextMap())
}
