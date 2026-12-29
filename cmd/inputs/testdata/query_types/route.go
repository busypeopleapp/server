package querytypes

import (
	"context"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
)

const resourceID = "test"

type Input struct {
	auth.AuthenticatedUser
	Name   string     `query:"name"`
	Active bool       `query:"active"`
	Limit  int64      `query:"limit"`
	Size   int        `query:"size"`
	Offset uint       `query:"offset"`
	Score  float64    `query:"score"`
	Page   uint32     `query:"page"`
	Since  time.Time  `query:"since"`
	Until  *time.Time `query:"until"`
}

func handle(_ context.Context, _ Input) (route.Response, error) {
	return route.Response{}, nil
}

func register(s *rest.Server) {
	rest.AddRoute(s, resourceID, http.MethodGet, "", handle)
}
