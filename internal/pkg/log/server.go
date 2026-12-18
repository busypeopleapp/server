package log

import (
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// FieldServer holds the field name holding the server that emits a log:
// one of [ServerREST], [ServerSFU], [ServerTURN].
const FieldServer = "server"

// The servers, values of [FieldServer].
const (
	// ServerREST is the API server: the REST server, its background jobs
	// and every module of cmd/server but the embedded SFU.
	ServerREST = "rest"
	// ServerSFU is the SFU, standalone (cmd/sfu) or embedded in the API
	// server.
	ServerSFU = "sfu"
	// ServerTURN is the TURN server (cmd/turn).
	ServerTURN = "turn"
)

// Server sets the [FieldServer] field of the loggers of a scope: the
// modules next to it, in an fx.Module or at the top of an app. A logger
// takes it once: a scope inside one that has it must not set it again.
func Server(name string) fx.Option {
	return fx.Decorate(func(logger *zap.Logger) *zap.Logger {
		return logger.With(zap.String(FieldServer, name))
	})
}
