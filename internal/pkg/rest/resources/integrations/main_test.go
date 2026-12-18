package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/integrations"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	integrationsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/integrations"
)

// publicURL is where the tests' API is reached.
const publicURL = "https://api.example"

func getInstance(t testing.TB) (*integrations.Resources, *integrationsMocks.Integrations) {
	t.Helper()
	m := integrationsMocks.NewIntegrations(t)
	return integrations.New(m, rest.Config{PublicURL: publicURL + "/"}, zap.NewNop()), m
}

// adminIn is a workspace admin's authentication.
func adminIn(ws, user types.IDV7) workspace.AuthenticatedWorkspaceAdmin {
	var in workspace.AuthenticatedWorkspaceAdmin
	in.WorkspaceID = ws
	in.Session.User = user
	return in
}

// assertRESTError checks an error is a REST error of a type.
func assertRESTError(t *testing.T, err error, want resterrors.ErrorType) *resterrors.Error {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, want, restErr.Type)
	return restErr
}
