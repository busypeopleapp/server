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

// HandlePostKey replaces the key of a node.
func (r *Resources) HandlePostKey(ctx context.Context, in PostKeyInput) (route.Response, error) {
	node, key, err := r.nodes.ReplaceKey(ctx, in.ID, in.DropOld, new(in.User.ID()))
	if err != nil {
		return route.Response{}, restError(ctx, err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   NodeKeyOutput{Node: getNodeOutput(node), Key: key, ControlURL: r.controlURL},
	}, nil
}

// RegisterPostKeyRoute registers the POST /nodes/{id}/key route on the REST server.
func (r *Resources) RegisterPostKeyRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/nodes/{id}/key",
		r.HandlePostKey,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&NodeKeyOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The node, with its new key"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The node does not exist"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "CallNodeEmbedded: the node is the embedded SFU"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Replace the key of a server of the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gives a new key, which cannot be read again. The previous one works until the new one is first used; with drop_old, it is revoked at once.",
			),
		),
	)
}
