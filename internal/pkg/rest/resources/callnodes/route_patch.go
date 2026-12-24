package callnodes

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatch changes a node.
func (r *Resources) HandlePatch(ctx context.Context, in PatchInput) (route.Response, error) {
	params := module.UpdateParams{
		Name:     in.Name,
		URL:      in.URL,
		TURNURLs: in.TURNURLs,
		Region:   in.Region,
		Capacity: in.Capacity,
		Actor:    new(in.User.ID()),
	}
	if in.State != nil {
		params.State = new(repository.CallNodeState(*in.State))
	}
	node, err := r.nodes.Update(ctx, in.ID, params)
	if err != nil {
		return route.Response{}, restError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getNodeOutput(node)}, nil
}

// RegisterPatchRoute registers the PATCH /nodes/{id} route on the REST server.
func (r *Resources) RegisterPatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/nodes/{id}",
		r.HandlePatch,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &NodeOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The node")),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The node does not exist"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"CallNodeNameUsed: another node has this name; CallNodeEmbedded: the node is the embedded SFU",
			),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A field is invalid, or does not apply to this kind of node"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change a server of the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Changes the name, addresses, region, capacity or state of an SFU or TURN server. To remove one without cutting calls, set it to draining, then wait until in_use is false.",
			),
		),
	)
}
