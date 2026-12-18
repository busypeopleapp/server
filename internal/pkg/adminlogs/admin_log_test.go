package adminlogs_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_AdminLogFromDB(t *testing.T) {
	t.Run("all fields populated", func(t *testing.T) {
		id := types.NewIDV7Random()
		admin := types.NewIDV7Random()
		requestID := types.NewIDV7Random()
		ip := netip.MustParseAddr("198.51.100.1")
		now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)

		log := adminlogs.AdminLogFromDB(&repository.AdminLog{
			ID:          id,
			Admin:       types.NullIDV7{IDV7: admin, Valid: true},
			CreatedAt:   now,
			Action:      repository.AdminLogActionDelete,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "abc-123",
			Metadata:    []byte(`{"reason":"manual"}`),
			RequestID:   types.NullIDV7{IDV7: requestID, Valid: true},
			IpAddress:   &ip,
		})

		assert.Equal(t, id, log.ID())
		assert.Equal(t, admin, *log.Admin())
		assert.Equal(t, now, log.CreatedAt())
		assert.Equal(t, repository.AdminLogActionDelete, log.Action())
		assert.Equal(t, repository.AdminLogSubjectTypeUser, log.SubjectType())
		assert.Equal(t, "abc-123", log.SubjectID())
		assert.JSONEq(t, `{"reason":"manual"}`, string(log.Metadata()))
		assert.Equal(t, requestID, *log.RequestID())
		assert.Equal(t, ip, *log.IPAddress())
	})

	t.Run("nullable fields absent", func(t *testing.T) {
		log := adminlogs.AdminLogFromDB(&repository.AdminLog{
			ID:          types.NewIDV7Random(),
			CreatedAt:   time.Now(),
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeWorkspace,
			SubjectID:   "x",
			Metadata:    []byte("{}"),
		})

		assert.Nil(t, log.Admin())
		assert.Nil(t, log.RequestID())
		assert.Nil(t, log.IPAddress())
	})
}
