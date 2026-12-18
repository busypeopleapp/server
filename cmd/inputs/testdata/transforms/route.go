package transforms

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
	Email    string `json:"email"    transform:"lowercase,trimSpaces"`
	Password string `json:"password"`
}

func register(s *rest.Server) {
	rest.AddRoute(s, resourceID, http.MethodPost, "",
		func(_ context.Context, _ Input) (route.Response, error) {
			return route.Response{}, nil
		},
	)
}
