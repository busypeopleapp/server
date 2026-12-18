package wrappedhandler

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
)

const resourceID = "test"

type Input struct {
	auth.MaybeAuthenticatedUser
}

func handle(_ context.Context, _ Input) (route.Response, error) {
	return route.Response{}, nil
}

func register(s *rest.Server) {
	rest.AddRoute(s, resourceID, http.MethodGet, "", wrap(handle))
}

func wrap[In any](h func(context.Context, In) (route.Response, error)) func(context.Context, In) (route.Response, error) {
	return h
}
