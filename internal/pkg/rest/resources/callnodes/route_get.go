package callnodes

import (
	"context"
	"fmt"
	"net/http"

	module "busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet lists the nodes.
func (r *Resources) HandleGet(ctx context.Context, in ListInput) (route.Response, error) {
	params := module.ListParams{
		OrderByName: in.Order == "name",
		Desc:        in.OrderDesc,
		Limit:       in.Limit(),
		Offset:      in.Offset(),
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	if in.Kind != "" {
		params.Kind = new(repository.CallNodeKind(in.Kind))
	}
	nodes, total, err := r.nodes.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the call nodes: %w", err)
	}
	list := slicesteroid.Map(nodes, getNodeOutput)
	resp, restErr := route.MakePaginatedResponse(ctx, NodesOutput{List: list}, int64(len(list)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET /nodes route on the REST server.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/nodes",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(&NodesOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Nodes list")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the servers of the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The SFU and TURN servers registered on the instance, the embedded SFU included, with their state, health and load.",
			),
		),
	)
}
