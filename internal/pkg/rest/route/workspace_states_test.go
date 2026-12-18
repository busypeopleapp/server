package route_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/rest/route"
)

func Test_WithAllowedInReadOnly(t *testing.T) {
	opts := applyOption(t, route.WithAllowedInReadOnly())
	assert.Equal(t, route.WorkspaceStates{ReadOnly: true}, opts.WorkspaceStates)
}

func Test_WithAllowedInLocked(t *testing.T) {
	// What runs in a locked workspace runs in a read_only one too.
	opts := applyOption(t, route.WithAllowedInLocked())
	assert.Equal(t, route.WorkspaceStates{ReadOnly: true, Locked: true}, opts.WorkspaceStates)
}

func Test_GetWorkspaceStates(t *testing.T) {
	t.Run("a write runs in an active workspace only by default", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		assert.Equal(t, route.WorkspaceStates{}, route.GetWorkspaceStates(r))
	})

	t.Run("reads run in a read_only workspace", func(t *testing.T) {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
			r := httptest.NewRequest(method, "/", nil)
			assert.Equal(t, route.WorkspaceStates{ReadOnly: true}, route.GetWorkspaceStates(r), method)
		}
	})

	t.Run("the route's states come from the context", func(t *testing.T) {
		states := route.WorkspaceStates{ReadOnly: true, Locked: true}
		r := httptest.NewRequest(http.MethodDelete, "/", nil)
		r = r.WithContext(route.WithWorkspaceStates(r.Context(), states))
		assert.Equal(t, states, route.GetWorkspaceStates(r))
	})
}
