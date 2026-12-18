package saas_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/workspaces"
)

func Test_Instance_CheckSlug(t *testing.T) {
	for want, err := range map[saas.SlugStatus]error{
		saas.SlugFree:     nil,
		saas.SlugTaken:    workspaces.ErrUsedSlug,
		saas.SlugReserved: workspaces.ErrReservedSlug,
		saas.SlugInvalid:  workspaces.ErrInvalidSlug,
	} {
		t.Run(string(want), func(t *testing.T) {
			i, m := getInstance(t)
			m.workspaces.On("CheckSlug", mock.Anything, "acme").Return(err).Once()
			got, checkErr := i.CheckSlug(t.Context(), "acme")
			require.NoError(t, checkErr)
			assert.Equal(t, want, got)
		})
	}

	t.Run("the check fails", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("CheckSlug", mock.Anything, "acme").Return(assert.AnError).Once()
		_, err := i.CheckSlug(t.Context(), "acme")
		require.ErrorIs(t, err, assert.AnError)
	})
}
