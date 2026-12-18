package integrations_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_CheckSocket(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("an integration in place, set up and on keeps its sockets", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.write.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		require.NoError(t, i.CheckSocket(t.Context(), ws, r.id, 1))
	})

	t.Run("a new secret closes the sockets of the previous one", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.write.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		require.ErrorIs(t, i.CheckSocket(t.Context(), ws, r.id, 0), realtime.ErrIntegrationRevoked)
	})

	t.Run("a removed, unknown or not set up integration is revoked", func(t *testing.T) {
		i, m := getInstance(t)
		removed := newRow(ws, testManifest())
		removed.removedAt = time.Now()
		pending := newRow(ws, testManifest())
		pending.state = "setup_pending"
		m.write.ExpectQuery("-- name: SelectIntegration :one").WithArgs(removed.id, ws).
			WillReturnRows(removed.rows())
		m.write.ExpectQuery("-- name: SelectIntegration :one").WithArgs(pending.id, ws).
			WillReturnRows(pending.rows())
		gone := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: SelectIntegration :one").WithArgs(gone, ws).WillReturnError(pgx.ErrNoRows)

		for _, id := range []types.IDV7{removed.id, pending.id, gone} {
			require.ErrorIs(t, i.CheckSocket(t.Context(), ws, id, 1), realtime.ErrIntegrationRevoked)
		}
	})

	t.Run("integrations off for the workspace close the sockets", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.write.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		err := i.CheckSocket(t.Context(), ws, r.id, 1)
		require.ErrorIs(t, err, realtime.ErrIntegrationsOff)
		require.ErrorIs(t, err, integrations.ErrUnavailable)
	})
}
