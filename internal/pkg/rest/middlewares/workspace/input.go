package workspace

import (
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// AuthenticatedWorkspaceAdmin requires an authenticated workspace administrator.
type AuthenticatedWorkspaceAdmin struct {
	AuthenticatedWorkspaceUser
}

// AuthenticatedWorkspaceUser requires an authenticated workspace member.
type AuthenticatedWorkspaceUser struct {
	ValidWorkspace
	auth.AuthenticatedUser
}

// ValidWorkspace requires a valid workspace from the request header.
type ValidWorkspace struct {
	OptionalWorkspace

	WorkspaceID types.IDV7 `header:"x-busypeople-workspace" description:"Workspace identifier to use" validate:"required"`
}

// OptionalWorkspace populates workspace from the request header if present.
type OptionalWorkspace struct {
	WorkspaceID types.IDV7 `header:"x-busypeople-workspace" description:"Workspace identifier to use"`
	Workspace   wsPkg.Workspace
}

// Check populates the workspace from the request context if present.
func (u *OptionalWorkspace) Check(r *http.Request) error {
	ws := GetWorkspace(r.Context())
	if ws != nil {
		u.Workspace = ws
		u.WorkspaceID = ws.ID()
	}
	return nil
}

// Check validates that a workspace is present in the request.
//
// `ValidWorkspace.WorkspaceID` shadows `OptionalWorkspace.WorkspaceID` so
// that the outer field can carry `validate:"required"`. Promotion does
// not copy the inner value through, and the inputs tool does not (yet)
// populate the outer field from the header for routes that embed
// `AuthenticatedWorkspaceUser` / `AuthenticatedWorkspaceAdmin`. We
// therefore propagate explicitly here so the validator sees the value
// resolved by the workspace middleware.
func (u *ValidWorkspace) Check(r *http.Request) error {
	if err := u.OptionalWorkspace.Check(r); err != nil {
		return err
	}

	if u.Workspace == nil {
		return resterrors.NewNotFound(
			locale.Get(r.Context()).Get("this resource needs a workspace"),
		)
	}

	u.WorkspaceID = u.OptionalWorkspace.WorkspaceID
	return checkState(r, u.Workspace)
}

// Check validates that the user is an authenticated member of the workspace.
func (u *AuthenticatedWorkspaceUser) Check(r *http.Request) error {
	if err := u.AuthenticatedUser.Check(r); err != nil {
		return err
	}

	if err := u.ValidWorkspace.Check(r); err != nil {
		return err
	}

	loc := locale.Get(r.Context())

	member, err := u.Workspace.IsMember(r.Context(), u.User.ID())
	if err != nil {
		return err
	}
	if !member {
		return resterrors.NewForbidden(
			loc.Get("You must be an authenticated user on this workspace to access this resource"),
		)
	}

	return nil
}

// Check validates that the user is an authenticated administrator of the
// workspace. An integration's token never passes.
func (u *AuthenticatedWorkspaceAdmin) Check(r *http.Request) error {
	if err := auth.RefuseIntegration(r.Context()); err != nil {
		return err
	}
	if err := u.AuthenticatedWorkspaceUser.Check(r); err != nil {
		return err
	}

	admin, err := u.Workspace.IsAdmin(r.Context(), u.User.ID())
	if err != nil {
		return err
	}

	if !admin {
		return resterrors.NewForbidden(
			locale.Get(r.Context()).
				Get("You must be an authenticated workspace administrator to access this resource"),
		)
	}

	return nil
}

// checkState refuses a request the workspace's state does not allow: a
// locked workspace runs only the routes allowed there, a read_only one
// only reads and the routes allowed there (see [route.WorkspaceStates]).
func checkState(r *http.Request, ws wsPkg.Workspace) error {
	allowed := route.GetWorkspaceStates(r)
	switch ws.State() {
	case repository.WorkspaceStateActive:
	case repository.WorkspaceStateLocked:
		if !allowed.Locked {
			return resterrors.NewWorkspaceLocked()
		}
	case repository.WorkspaceStateReadOnly:
		if !allowed.ReadOnly {
			return resterrors.NewWorkspaceReadOnly()
		}
	}
	return nil
}
