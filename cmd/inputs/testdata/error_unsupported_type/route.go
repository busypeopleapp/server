package errorunsupportedtype

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

const resourceID = "test"

type Input struct {
	auth.MaybeAuthenticatedUser

	Workspace *types.IDV7 `query:"workspace"`
}

func handle(_ context.Context, _ Input) (route.Response, error) {
	return route.Response{}, nil
}

func register(s *rest.Server) {
	rest.AddRoute(s, resourceID, http.MethodGet, "", handle)
}
