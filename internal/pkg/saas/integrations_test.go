package saas_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Instance_PutIntegration(t *testing.T) {
	const manifestURL = "https://bot.example.com/manifest.json"

	t.Run("in the workspace of the SaaS's identifier", func(t *testing.T) {
		i, m := getInstance(t)
		w := acmeWorkspace(t, types.NewIDV7Random(), types.NullIDV7{})
		want := integrations.Integration{ID: types.NewIDV7Random(), SetUp: true}
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(w, nil).Once()
		m.integrations.On("Put", mock.Anything, w.ID(), manifestURL).Return(want, true, nil).Once()
		got, added, err := i.PutIntegration(t.Context(), "acme", manifestURL)
		require.NoError(t, err)
		assert.True(t, added)
		assert.Equal(t, want, got)
	})

	t.Run("an unknown workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(nil, workspaces.ErrNoSuchWorkspace).Once()
		_, _, err := i.PutIntegration(t.Context(), "acme", manifestURL)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})

	t.Run("a deleted workspace", func(t *testing.T) {
		i, m := getInstance(t)
		w := wsMock.NewWorkspace(t)
		w.On("DeletedAt").Return(new(time.Now()))
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(w, nil).Once()
		_, _, err := i.PutIntegration(t.Context(), "acme", manifestURL)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})
}
