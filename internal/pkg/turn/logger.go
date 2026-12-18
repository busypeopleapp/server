package turn

import (
	"fmt"

	"github.com/pion/logging"
	"go.uber.org/zap"
)

// loggerFactory sends pion's logs to zap. pion logs every request a
// client got wrong as an error: the internet's noise, so its errors are
// warnings here, and its info debug.
type loggerFactory struct {
	logger *zap.Logger
}

func (f loggerFactory) NewLogger(scope string) logging.LeveledLogger {
	return pionLogger{logger: f.logger.With(zap.String("scope", scope)).Sugar()}
}

type pionLogger struct {
	logger *zap.SugaredLogger
}

func (l pionLogger) Trace(string)                   {}
func (l pionLogger) Tracef(string, ...any)          {}
func (l pionLogger) Debug(msg string)               { l.logger.Debug(msg) }
func (l pionLogger) Debugf(format string, a ...any) { l.logger.Debug(fmt.Sprintf(format, a...)) }
func (l pionLogger) Info(msg string)                { l.logger.Debug(msg) }
func (l pionLogger) Infof(format string, a ...any)  { l.logger.Debug(fmt.Sprintf(format, a...)) }
func (l pionLogger) Warn(msg string)                { l.logger.Warn(msg) }
func (l pionLogger) Warnf(format string, a ...any)  { l.logger.Warn(fmt.Sprintf(format, a...)) }
func (l pionLogger) Error(msg string)               { l.logger.Warn(msg) }
func (l pionLogger) Errorf(format string, a ...any) { l.logger.Warn(fmt.Sprintf(format, a...)) }
