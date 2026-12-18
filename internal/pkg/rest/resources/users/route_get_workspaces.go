package users

import (
	"context"
	"fmt"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetWorkspaces handles the GET request to list a user's workspace
// memberships: the user's own, or anyone's for an instance admin. It
// needs no workspace, so a session opened outside any workspace can find
// where to go.
func (r *Resources) HandleGetWorkspaces(ctx context.Context, in GetWorkspacesInput) (route.Response, error) {
	if in.User == nil || (!in.User.InstanceAdmin() && in.User.ID() != in.UserID) {
		return route.Response{}, resterrors.NewForbidden()
	}
	memberships, err := r.workspaces.GetUserWorkspaceMemberships(ctx, in.UserID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get user workspaces: %w", err)
	}
	wss, err := r.workspaces.GetUserWorkspaces(ctx, in.UserID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get user workspaces: %w", err)
	}
	byID := make(map[types.IDV7]workspaces.Workspace, len(wss))
	for _, ws := range wss {
		byID[ws.ID()] = ws
	}

	list := make([]UserWorkspaceMembershipOutput, 0, len(memberships))
	for _, m := range memberships {
		out := UserWorkspaceMembershipOutput{
			ID:      m.ID,
			Slug:    m.Slug,
			IsAdmin: m.IsAdmin,
			Since:   m.Since,
		}
		if ws, ok := byID[m.ID]; ok {
			out.Name = ws.Name()
			out.State = string(ws.State())
			if out.URL, err = ws.URL(ctx); err != nil {
				r.logger.Warn("failed to generate workspace url", zap.Error(err))
			}
		}
		list = append(list, out)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   UserWorkspaceMembershipsOutput{List: list},
	}, nil
}

// RegisterGetWorkspacesRoute registers the GET /{user_id}/workspaces route.
func (r *Resources) RegisterGetWorkspacesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{user_id}/workspaces",
		r.HandleGetWorkspaces,
		route.WithResponse(
			http.StatusOK,
			&UserWorkspaceMembershipsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User workspace memberships"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Another user's workspaces, for a user who is not an instance admin"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get user workspaces")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Returns the workspaces the user is an active member of, deleted ones left out, oldest membership first. A user reads their own, with any session, also one opened outside any workspace; instance admins read anyone's.",
			),
		),
	)
}
