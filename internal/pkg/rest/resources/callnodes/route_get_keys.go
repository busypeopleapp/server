package callnodes

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetKeys gives the state of the keys of the calls.
func (r *Resources) HandleGetKeys(ctx context.Context, _ GetKeysInput) (route.Response, error) {
	states, err := r.nodes.KeyStates(ctx)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the keys of the calls: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   KeysOutput{List: slicesteroid.Map(states, getKeyOutput)},
	}, nil
}

// RegisterGetKeysRoute registers the GET /keys route on the REST server.
func (r *Resources) RegisterGetKeysRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/keys",
		r.HandleGetKeys,
		route.WithResponse(http.StatusOK, &KeysOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The state of the keys")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get the state of the keys of the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The keys that sign the room tokens and the TURN credentials: their age, and the nodes that wait for the current one. Never their secrets.",
			),
		),
	)
}
