package projectgroups_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// Creating a project or a project group is never open to integrations:
// the route has no integration scope, whatever scopes the token holds.
func Test_Resource_CreateRefusesIntegrations(t *testing.T) {
	r, _ := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	r.RegisterPostRoute(s)
	ctx := integrations.WithAccess(t.Context(), integrations.Access{
		Integration: types.NewIDV7Random(),
		Workspace:   types.NewIDV7Random(),
		Bot:         types.NewIDV7Random(),
		Scopes:      []integrations.Scope{integrations.ScopeTasksWrite},
	})
	rec := httptest.NewRecorder()
	s.Handler().
		ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/project-groups", strings.NewReader(`{"name":"Plan"}`)))

	require.Equal(t, http.StatusForbidden, rec.Code)
	var body resterrors.Error
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, resterrors.IntegrationScope, body.Type)
}
