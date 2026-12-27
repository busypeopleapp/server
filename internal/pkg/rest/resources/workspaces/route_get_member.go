package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMember returns a single member of the session workspace
// (identified by `x-busypeople-workspace`). Available to any active
// member of the workspace — same visibility as the listing route.
//
// The path id is a USER id; a non-member user (or unknown user) yields
// a 404 to avoid leaking membership of other workspaces. The response
// reports the workspace admin flag, NOT the project admin flag.
func (r *Resources) HandleGetMember(ctx context.Context, in GetMemberInput) (route.Response, error) {
	loc := locale.Get(ctx)

	m, err := r.ws.GetMember(ctx, in.WorkspaceID, in.UserID)
	if errors.Is(err, wsPkg.ErrNotMember) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("user is not a member of this workspace"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get workspace member: %w", err)
	}

	out, err := r.memberOutputs(ctx, in.WorkspaceID, []wsPkg.WorkspaceMember{m})
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out[0]}, nil
}

// RegisterGetMemberRoute registers GET /members/{id}.
func (r *Resources) RegisterGetMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/members/{user_id}",
		r.HandleGetMember,
		route.WithResponse(
			http.StatusOK,
			&WorkspaceMemberOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace member information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User is not a member of this workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get workspace member by id")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns identity, name fields and the workspace admin flag for one member of the session workspace",
			),
		),
		route.WithAnyIntegration(),
	)
}
