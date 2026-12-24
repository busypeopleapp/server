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

// HandleDelete deletes a node.
func (r *Resources) HandleDelete(ctx context.Context, in DeleteInput) (http.Header, error) {
	if err := r.nodes.Delete(ctx, in.ID, in.Force, new(in.User.ID())); err != nil {
		return nil, restError(ctx, err)
	}
	return nil, nil
}

// RegisterDeleteRoute registers the DELETE /nodes/{id} route on the REST server.
func (r *Resources) RegisterDeleteRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/nodes/{id}",
		r.HandleDelete,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Node deleted")),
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
				"CallNodeInUse: the node carries calls; CallNodeEmbedded: the node is the embedded SFU",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a server of the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Revokes an SFU or TURN server: it can no longer connect. One in use is refused, unless force is true, which ends its calls. It does not stop the server itself. After a TURN server, the TURN key rotates.",
			),
		),
	)
}
