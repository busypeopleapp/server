package realtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutPresence sets the status the caller chose.
func (r *Resources) HandlePutPresence(ctx context.Context, in PutPresenceInput) (http.Header, error) {
	err := r.realtime.SetStatus(ctx, in.User.ID(), module.Status(in.Status))
	if errors.Is(err, module.ErrDisabled) {
		return nil, resterrors.NewNoRealtime()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to set presence status: %w", err)
	}
	return nil, nil
}

// HandleGetPresence returns the presence of members of the session
// workspace. Users that are not members are left out.
func (r *Resources) HandleGetPresence(ctx context.Context, in GetPresenceInput) (route.Response, error) {
	members := make([]types.IDV7, 0, len(in.Users))
	for _, u := range in.Users {
		ok, err := r.workspaces.IsMember(ctx, in.WorkspaceID, u)
		if err != nil {
			return route.Response{}, fmt.Errorf("failed to check workspace membership: %w", err)
		}
		if ok {
			members = append(members, u)
		}
	}
	list, err := r.realtime.GetPresence(ctx, members)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read presence: %w", err)
	}
	out := PresencesOutput{List: make([]PresenceOutput, 0, len(list))}
	for _, p := range list {
		out.List = append(out.List, getPresenceOutput(p))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterPutPresenceRoute registers PUT /presence.
func (r *Resources) RegisterPutPresenceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPut,
		"/presence",
		r.HandlePutPresence,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Status set"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set my presence status")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Sets the status shown while connected: online (none chosen), away or dnd. It is published to the caller's workspaces",
			),
		),
	)
}

// RegisterGetPresenceRoute registers GET /presence.
func (r *Resources) RegisterGetPresenceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/presence",
		r.HandleGetPresence,
		route.WithResponse(
			http.StatusOK,
			&PresencesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Presence of the requested members"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get presence")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the presence of members of the session workspace; users that are not members are left out",
			),
		),
	)
}
