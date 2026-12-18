package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/health"
	dbMock "busypeople.tech/server/testhelpers/mocks/internals/db"
)

// limits are the health settings' defaults.
var limits = db.HealthLimits{PingTimeout: time.Second, SlowPing: 500 * time.Millisecond, BusyPool: 0.8}

func TestDB_CheckHealth_Green(t *testing.T) {
	read, write := dbMock.NewQuerier(t), dbMock.NewQuerier(t)
	read.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, nil)
	write.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, nil)

	res := db.NewDB(read, write).CheckHealth(t.Context(), limits)

	assert.Equal(t, health.StatusGreen, res.Status)
	assert.Contains(t, res.Details, "read")
	assert.Contains(t, res.Details, "write")
}

func TestDB_CheckHealth_ReadDown(t *testing.T) {
	read, write := dbMock.NewQuerier(t), dbMock.NewQuerier(t)
	read.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, errors.New("connection refused"))
	write.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, nil)

	res := db.NewDB(read, write).CheckHealth(t.Context(), limits)

	assert.Equal(t, health.StatusRed, res.Status)
	assert.Equal(t, "the read database is down", res.Message)
}

func TestDB_CheckHealth_WriteDown(t *testing.T) {
	read, write := dbMock.NewQuerier(t), dbMock.NewQuerier(t)
	read.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, nil)
	write.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, errors.New("connection refused"))

	res := db.NewDB(read, write).CheckHealth(t.Context(), limits)

	assert.Equal(t, health.StatusRed, res.Status)
	assert.Equal(t, "the write database is down", res.Message)
}

func TestDB_CheckHealth_TimeoutWithoutPoolIsRed(t *testing.T) {
	read, write := dbMock.NewQuerier(t), dbMock.NewQuerier(t)
	read.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, nil)
	write.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, context.DeadlineExceeded)

	res := db.NewDB(read, write).CheckHealth(t.Context(), limits)

	assert.Equal(t, health.StatusRed, res.Status)
}

func TestDB_CheckHealth_Slow(t *testing.T) {
	read, write := dbMock.NewQuerier(t), dbMock.NewQuerier(t)
	read.EXPECT().Exec(mock.Anything, "SELECT 1").
		Run(func(context.Context, string, ...any) { time.Sleep(limits.SlowPing + 50*time.Millisecond) }).
		Return(pgconn.CommandTag{}, nil)
	write.EXPECT().Exec(mock.Anything, "SELECT 1").Return(pgconn.CommandTag{}, nil)

	res := db.NewDB(read, write).CheckHealth(t.Context(), limits)

	assert.Equal(t, health.StatusYellow, res.Status)
	assert.Equal(t, "the read database is slow to answer", res.Message)
}
