package errorfieldshadow

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

const resourceID = "test"

type Input struct {
	auth.MaybeAuthenticatedUser
	workspace.OptionalWorkspace

	// Workspace shadows workspace.OptionalWorkspace.Workspace
	Workspace *types.IDV7 `json:"workspace,omitzero"`
}

func handle(_ context.Context, _ Input) (route.Response, error) {
	return route.Response{}, nil
}

func register(s *rest.Server) {
	rest.AddRoute(s, resourceID, http.MethodGet, "", handle)
}
