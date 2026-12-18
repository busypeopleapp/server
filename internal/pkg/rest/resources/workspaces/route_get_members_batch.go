package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMembersBatch is the batch sibling of `HandleGetMember`:
// resolves a list of user ids against the session workspace in a
// single round-trip. Same visibility model — any active workspace
// member may call it.
//
// Unknown / non-member / inactive ids are silently skipped: the
// response carries one entry per id that resolves to an active
// member, in user-id ASC order. Callers diff against their input to
// detect missing users. The route is NOT paginated — the input slice
// caps the result size (max=100, enforced by the input validator).
func (r *Resources) HandleGetMembersBatch(ctx context.Context, in GetMembersBatchInput) (route.Response, error) {
	members, err := r.ws.GetMembers(ctx, in.WorkspaceID, in.UserIDs)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get workspace members batch: %w", err)
	}

	list, err := r.withBots(ctx, in.WorkspaceID, slicesteroid.Map(members, NewWorkspaceMemberOutput))
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   WorkspaceMembersOutput{List: list},
	}, nil
}

// RegisterGetMembersBatchRoute registers GET /members_batch.
func (r *Resources) RegisterGetMembersBatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/members_batch",
		r.HandleGetMembersBatch,
		route.WithResponse(
			http.StatusOK,
			&WorkspaceMembersOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Workspace members matched by id"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User id list is empty or exceeds the per-request cap"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Batch fetch workspace members by id")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Resolves a list of user ids against the session workspace. Same response shape as the search route; unknown / inactive ids are simply absent from the result.",
			),
		),
		route.WithAnyIntegration(),
	)
}
