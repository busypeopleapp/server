package route_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/route"
)

func Test_WithScope(t *testing.T) {
	t.Run("sets the scope", func(t *testing.T) {
		opts := applyOption(t, route.WithScope("tasks:write"))
		assert.Equal(t, route.Scope("tasks:write"), opts.Scope)
	})

	for _, scope := range []string{"", "tasks", "tasks:delete", "Tasks:read", ":read", "*"} {
		t.Run("refuses "+scope, func(t *testing.T) {
			var opts route.Options
			require.Error(t, route.WithScope(scope)(&opts))
			assert.Empty(t, opts.Scope)
		})
	}

	t.Run("refuses a second scope", func(t *testing.T) {
		opts := applyOption(t, route.WithScope("tasks:read"))
		require.Error(t, route.WithScope("chats:read")(&opts))
		require.Error(t, route.WithAnyIntegration()(&opts))
		assert.Equal(t, route.Scope("tasks:read"), opts.Scope)
	})
}

func Test_WithAnyIntegration(t *testing.T) {
	opts := applyOption(t, route.WithAnyIntegration())
	assert.Equal(t, route.ScopeAnyIntegration, opts.Scope)
	require.Error(t, route.WithScope("tasks:read")(&opts))
}

func Test_ScopeContext(t *testing.T) {
	assert.Empty(t, route.GetScope(t.Context()))
	ctx := route.WithScopeContext(t.Context(), "pages:read")
	assert.Equal(t, route.Scope("pages:read"), route.GetScope(ctx))
}
