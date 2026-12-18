package mfa_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Reset(t *testing.T) {
	t.Run("removes everything and writes the admin log", func(t *testing.T) {
		i, m := getInstance(t)
		user, admin := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteMFAFactorsByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 2))
		m.write.ExpectExec("-- name: DeleteRecoveryCodesByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 10))
		m.write.ExpectExec("-- name: DeleteTrustedBrowsersByUser").WithArgs(user).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.adminLogs.On("Create", mock.Anything, adminlogs.CreateParams{
			Admin:       &admin,
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   user.String(),
			Metadata:    map[string]string{"mfa": "reset"},
		}, mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		subject := expectMail(t, m, user, "mfa_reset")

		require.NoError(t, i.Reset(t.Context(), user, admin))
		assert.Equal(t, "Your second factors were removed", subject())
	})
}
