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

// HandlePost registers a node, and gives its key.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	node, key, err := r.nodes.Create(ctx, module.CreateParams{
		Kind:     repository.CallNodeKind(in.Kind),
		Name:     in.Name,
		URL:      in.URL,
		TURNURLs: in.TURNURLs,
		Region:   in.Region,
		Capacity: in.Capacity,
		State:    repository.CallNodeState(in.State),
		Actor:    new(in.User.ID()),
	})
	if err != nil {
		return route.Response{}, restError(ctx, err)
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   NodeKeyOutput{Node: getNodeOutput(node), Key: key, ControlURL: r.controlURL},
	}, nil
}

// RegisterPostRoute registers the POST /nodes route on the REST server.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/nodes",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&NodeKeyOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The node, with its key"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "CallNodeNameUsed: another node has this name"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A field is invalid, or does not apply to this kind of node"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a server for the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Registers an SFU or a TURN server, and gives its key, which cannot be read again. It starts no server: start it then with this key and control_url.",
			),
		),
	)
}
