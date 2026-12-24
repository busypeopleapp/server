package callnodes

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID reads a node.
func (r *Resources) HandleGetByID(ctx context.Context, in GetInput) (route.Response, error) {
	node, err := r.nodes.Get(ctx, in.ID)
	if err != nil {
		return route.Response{}, restError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getNodeOutput(node)}, nil
}

// RegisterGetByIDRoute registers the GET /nodes/{id} route on the REST server.
func (r *Resources) RegisterGetByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/nodes/{id}",
		r.HandleGetByID,
		route.WithResponse(http.StatusOK, &NodeOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The node")),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The node does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a server of the calls")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "One SFU or TURN server, with its state, health and load."),
		),
	)
}
