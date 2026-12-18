package plans_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

func Test_PlanFromDB(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	id := types.NewIDV7Random()

	data := &repository.Plan{
		ID:               id,
		Name:             "premium",
		Users:            db.FromInt4(50),
		Storage:          db.FromInt8(1073741824),
		Messages:         db.FromInt8(10000),
		Projects:         db.FromInt4(20),
		Documents:        db.FromInt4(100),
		CallParticipants: db.FromInt4(25),
		CallHours:        db.FromInt4(40),
		CreatedAt:        now,
		UpdatedAt:        now.Add(time.Hour),
	}

	q := plans.PlanFromDB(data)

	assert.Equal(t, id, q.ID())
	assert.Equal(t, "premium", q.Name())
	assert.Equal(t, int32(50), *q.Users())
	assert.Equal(t, int64(1073741824), *q.Storage())
	assert.Equal(t, int64(10000), *q.Messages())
	assert.Equal(t, int32(20), *q.Projects())
	assert.Equal(t, int32(100), *q.Documents())
	assert.Equal(t, int32(25), *q.CallParticipants())
	assert.Equal(t, int32(40), *q.CallHours())
	assert.Equal(t, now, q.CreatedAt())
	assert.Equal(t, now.Add(time.Hour), q.UpdatedAt())
}

func Test_PlanFromDB_NilLimits(t *testing.T) {
	q := plans.PlanFromDB(&repository.Plan{Name: "unlimited"})

	assert.Equal(t, "unlimited", q.Name())
	assert.Nil(t, q.Users())
	assert.Nil(t, q.Storage())
	assert.Nil(t, q.Messages())
	assert.Nil(t, q.Projects())
	assert.Nil(t, q.Documents())
	assert.Nil(t, q.CallParticipants())
	assert.Nil(t, q.CallHours())
}
