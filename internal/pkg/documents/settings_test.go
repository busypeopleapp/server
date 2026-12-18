package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_RequireEnabled(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("enabled", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(true, nil).Once()
		require.NoError(t, i.RequireEnabled(t.Context(), ws))
	})

	t.Run("turned off or left out of the plan", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(false, nil).Once()
		require.ErrorIs(t, i.RequireEnabled(t.Context(), ws), documents.ErrDisabled)
	})

	t.Run("registered as a plan feature", func(t *testing.T) {
		assert.True(t, plans.KnownFeature(documents.PlanFeature))
	})
}
