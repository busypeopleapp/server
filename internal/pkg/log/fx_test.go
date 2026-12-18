package log_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/fx/fxevent"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/log"
)

func newTestZapLogger() (*log.ZapLogger, *observer.ObservedLogs) {
	core, logs := observer.New(zap.DebugLevel)
	return &log.ZapLogger{Logger: zap.New(core)}, logs
}

func TestZapLogger_OnStartExecuting(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.OnStartExecuting{
		FunctionName: "myFunc",
		CallerName:   "myCaller",
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "OnStart hook executing", entries[0].Message)
}

func TestZapLogger_OnStartExecuted_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.OnStartExecuted{
		FunctionName: "myFunc",
		CallerName:   "myCaller",
		Runtime:      time.Millisecond * 10,
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "OnStart hook executed", entries[0].Message)
}

func TestZapLogger_OnStartExecuted_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.OnStartExecuted{
		FunctionName: "myFunc",
		CallerName:   "myCaller",
		Err:          errors.New("start failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "OnStart hook failed", entries[0].Message)
}

func TestZapLogger_OnStopExecuting(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.OnStopExecuting{
		FunctionName: "myFunc",
		CallerName:   "myCaller",
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "OnStop hook executing", entries[0].Message)
}

func TestZapLogger_OnStopExecuted_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.OnStopExecuted{
		FunctionName: "myFunc",
		CallerName:   "myCaller",
		Runtime:      time.Millisecond * 5,
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "OnStop hook executed", entries[0].Message)
}

func TestZapLogger_OnStopExecuted_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.OnStopExecuted{
		FunctionName: "myFunc",
		CallerName:   "myCaller",
		Err:          errors.New("stop failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "OnStop hook failed", entries[0].Message)
}

func TestZapLogger_Supplied_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Supplied{
		TypeName: "int",
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "supplied", entries[0].Message)
}

func TestZapLogger_Supplied_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Supplied{
		TypeName: "int",
		Err:      errors.New("supply failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
}

func TestZapLogger_Provided(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Provided{
		ConstructorName: "NewFoo",
		OutputTypeNames: []string{"Foo", "Bar"},
		ModuleName:      "mymod",
	})

	entries := logs.All()
	assert.Len(t, entries, 2)
	for _, e := range entries {
		assert.Equal(t, zap.DebugLevel, e.Level)
		assert.Equal(t, "provided", e.Message)
	}
}

func TestZapLogger_Provided_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Provided{
		ConstructorName: "NewFoo",
		OutputTypeNames: []string{"Foo"},
		Err:             errors.New("provide failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 2)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, zap.WarnLevel, entries[1].Level)
}

func TestZapLogger_Replaced_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Replaced{
		OutputTypeNames: []string{"Foo"},
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, "replaced", entries[0].Message)
}

func TestZapLogger_Replaced_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Replaced{
		OutputTypeNames: []string{"Foo"},
		Err:             errors.New("replace failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 2)
	assert.Equal(t, zap.WarnLevel, entries[1].Level)
}

func TestZapLogger_Decorated(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Decorated{
		DecoratorName:   "DecorateFoo",
		OutputTypeNames: []string{"Foo"},
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, "decorated", entries[0].Message)
}

func TestZapLogger_Decorated_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Decorated{
		DecoratorName:   "DecorateFoo",
		OutputTypeNames: []string{"Foo"},
		Err:             errors.New("decorate failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 2)
	assert.Equal(t, zap.WarnLevel, entries[1].Level)
}

func TestZapLogger_Run_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Run{
		Name:    "myFunc",
		Kind:    "invoke",
		Runtime: time.Millisecond,
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "run", entries[0].Message)
}

func TestZapLogger_Run_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Run{
		Name: "myFunc",
		Kind: "invoke",
		Err:  errors.New("run failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "error returned", entries[0].Message)
}

func TestZapLogger_Invoking(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Invoking{
		FunctionName: "myFunc",
		ModuleName:   "mymod",
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, "invoking", entries[0].Message)
}

func TestZapLogger_Invoked_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Invoked{
		FunctionName: "myFunc",
	})

	entries := logs.All()
	assert.Empty(t, entries)
}

func TestZapLogger_Invoked_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Invoked{
		FunctionName: "myFunc",
		Err:          errors.New("invoke failed"),
	})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "invoke failed", entries[0].Message)
}

func TestZapLogger_Started_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Started{})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, "started", entries[0].Message)
}

func TestZapLogger_Started_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Started{Err: errors.New("start failed")})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "start failed", entries[0].Message)
}

func TestZapLogger_Stopping(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Stopping{Signal: os.Interrupt})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.DebugLevel, entries[0].Level)
	assert.Equal(t, "received signal", entries[0].Message)
}

func TestZapLogger_Stopped_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Stopped{Err: errors.New("stop failed")})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
}

func TestZapLogger_Stopped_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Stopped{})

	entries := logs.All()
	assert.Empty(t, entries)
}

func TestZapLogger_RollingBack(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.RollingBack{StartErr: errors.New("start failed")})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "start failed, rolling back", entries[0].Message)
}

func TestZapLogger_RolledBack_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.RolledBack{Err: errors.New("rollback failed")})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
}

func TestZapLogger_RolledBack_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.RolledBack{})

	entries := logs.All()
	assert.Empty(t, entries)
}

func TestZapLogger_LoggerInitialized_Success(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.LoggerInitialized{ConstructorName: "NewLogger"})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, "initialized custom fxevent.Logger", entries[0].Message)
}

func TestZapLogger_LoggerInitialized_Error(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.LoggerInitialized{Err: errors.New("init failed")})

	entries := logs.All()
	assert.Len(t, entries, 1)
	assert.Equal(t, zap.WarnLevel, entries[0].Level)
	assert.Equal(t, "custom logger initialization failed", entries[0].Message)
}

func TestZapLogger_ModuleField(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Invoking{
		FunctionName: "myFunc",
		ModuleName:   "mymod",
	})

	entries := logs.All()
	assert.Len(t, entries, 1)

	var found bool
	for _, f := range entries[0].Context {
		if f.Key == "module" {
			assert.Equal(t, "mymod", f.String)
			found = true
		}
	}
	assert.True(t, found, "expected module field")
}

func TestZapLogger_ModuleField_Empty(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Invoking{
		FunctionName: "myFunc",
		ModuleName:   "",
	})

	entries := logs.All()
	assert.Len(t, entries, 1)

	for _, f := range entries[0].Context {
		assert.NotEqual(t, "module", f.Key, "empty module name should be skipped")
	}
}

func TestZapLogger_MaybeBool_True(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Provided{
		ConstructorName: "NewFoo",
		OutputTypeNames: []string{"Foo"},
		Private:         true,
	})

	entries := logs.All()
	assert.Len(t, entries, 1)

	var found bool
	for _, f := range entries[0].Context {
		if f.Key == "private" {
			found = true
		}
	}
	assert.True(t, found, "expected private field when true")
}

func TestZapLogger_MaybeBool_False(t *testing.T) {
	l, logs := newTestZapLogger()
	l.LogEvent(&fxevent.Provided{
		ConstructorName: "NewFoo",
		OutputTypeNames: []string{"Foo"},
		Private:         false,
	})

	entries := logs.All()
	assert.Len(t, entries, 1)

	for _, f := range entries[0].Context {
		assert.NotEqual(t, "private", f.Key, "false private should be skipped")
	}
}
