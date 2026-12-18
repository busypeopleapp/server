package workspaceauth

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
)

const resourceID = "test"

type Input struct {
	workspace.AuthenticatedWorkspaceAdmin
	Name string `json:"name"`
}

func register(s *rest.Server) {
	rest.AddRoute(s, resourceID, http.MethodPost, "",
		func(_ context.Context, _ Input) (route.Response, error) {
			return route.Response{}, nil
		},
	)
}
