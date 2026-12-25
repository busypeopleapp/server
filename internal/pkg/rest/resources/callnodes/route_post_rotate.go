package callnodes

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostRotate rotates a key of the calls.
func (r *Resources) HandlePostRotate(ctx context.Context, in PostRotateInput) (route.Response, error) {
	state, err := r.nodes.RotateKey(ctx, repository.CallKeyKind(in.Kind), in.DropOld, new(in.User.ID()))
	if err != nil {
		return route.Response{}, restError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getKeyOutput(state)}, nil
}

// RegisterPostRotateRoute registers the POST /keys/{kind}/rotate route on the REST server.
func (r *Resources) RegisterPostRotateRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/keys/{kind}/rotate",
		r.HandlePostRotate,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &KeyOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The state of the new key")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"CallKeyRotating: nodes still wait for the current key; CallTurnSecretSet: the calls.turn_secret setting is set",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Rotate a key of the calls")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Creates a new room or TURN key. The previous one works for an hour more once every node in service has the new one. For a key that leaked, drop_old removes the previous ones at once: devices in a call reconnect.",
			),
		),
	)
}
