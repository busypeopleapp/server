package log

import (
	"context"
	"errors"

	"go.uber.org/zap/zapcore"
)

// CanceledCore wraps a core so that an entry carrying a canceled context's
// error (a client that left, a server stopping) is written at debug level,
// without its stack trace: not a fault to look into. Deadlines exceeded
// (a route timeout) keep their level.
func CanceledCore(core zapcore.Core) zapcore.Core {
	return &canceledCore{Core: core}
}

// canceledCore is the core of [CanceledCore].
type canceledCore struct {
	zapcore.Core

	// canceled tells a field added with With carries a canceled error.
	canceled bool
}

// With adds fields, remembering whether one carries a canceled error.
func (c *canceledCore) With(fields []zapcore.Field) zapcore.Core {
	return &canceledCore{Core: c.Core.With(fields), canceled: c.canceled || hasCanceled(fields)}
}

// Check adds the core to entries its wrapped core logs; their level is
// settled in Write, once their fields are known.
func (c *canceledCore) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(ent.Level) {
		return ce.AddCore(ent, c)
	}
	return ce
}

// Write writes an entry, at debug level when it carries a canceled error.
func (c *canceledCore) Write(ent zapcore.Entry, fields []zapcore.Field) error {
	if ent.Level <= zapcore.DebugLevel || !c.canceled && !hasCanceled(fields) {
		return c.Core.Write(ent, fields)
	}
	ent.Level, ent.Stack = zapcore.DebugLevel, ""
	if checked := c.Core.Check(ent, nil); checked != nil {
		checked.Write(fields...)
	}
	return nil
}

// hasCanceled tells whether fields carry a canceled context's error.
func hasCanceled(fields []zapcore.Field) bool {
	for _, f := range fields {
		if f.Type != zapcore.ErrorType {
			continue
		}
		if err, ok := f.Interface.(error); ok && errors.Is(err, context.Canceled) {
			return true
		}
	}
	return false
}
