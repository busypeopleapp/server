package callnodes_test

import (
	"testing"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/callnodes"
	"busypeople.tech/server/testhelpers"
	callnodesMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/callnodes"
)

func getInstance(t testing.TB) (*callnodes.Resources, *callnodesMocks.CallNodes) {
	t.Helper()
	nodes := callnodesMocks.NewCallNodes(t)
	return callnodes.New(
		nodes,
		callnodesMocks.NewControl(t),
		rest.Config{PublicURL: "https://api.example.test/"},
	), nodes
}

// admin is a signed in instance admin.
func admin(t testing.TB) auth.AuthenticatedInstanceAdmin {
	t.Helper()
	var in auth.AuthenticatedInstanceAdmin
	in.User = testhelpers.GetTestAdminUser(t)
	return in
}
