package broker_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/health"
)

// outboxMaxAge is the health setting's default.
const outboxMaxAge = time.Minute

func TestEvaluateHealth(t *testing.T) {
	fresh := &repository.SelectOutboxBacklogRow{Pending: 3, OldestSeconds: 2}
	late := &repository.SelectOutboxBacklogRow{Pending: 300, OldestSeconds: outboxMaxAge.Seconds() + 1}
	failed := errors.New("connection refused")

	tests := []struct {
		name      string
		connected bool
		backlog   *repository.SelectOutboxBacklogRow
		err       error
		want      health.Status
	}{
		{"connected, outbox fresh", true, fresh, nil, health.StatusGreen},
		{"connected, outbox late", true, late, nil, health.StatusYellow},
		{"connected, outbox unreadable", true, nil, failed, health.StatusYellow},
		{"disconnected, outbox fresh", false, fresh, nil, health.StatusYellow},
		{"disconnected, outbox late", false, late, nil, health.StatusRed},
		{"disconnected, outbox unreadable", false, nil, failed, health.StatusRed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := broker.EvaluateHealth(tt.connected, tt.backlog, tt.err, outboxMaxAge)
			assert.Equal(t, tt.want, res.Status)
			assert.Equal(t, tt.connected, res.Details["connected"])
		})
	}
}

func TestInstance_CheckHealth_NotStarted(t *testing.T) {
	i, m := getTestInstance(t)
	m.write.ExpectQuery("-- name: SelectOutboxBacklog").
		WillReturnRows(m.write.NewRows([]string{"pending", "oldest_seconds"}).AddRow(int64(0), float64(0)))

	res := i.CheckHealth(t.Context(), outboxMaxAge)

	assert.Equal(t, health.StatusYellow, res.Status)
	assert.Equal(t, false, res.Details["connected"])
}
