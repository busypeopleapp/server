package saas

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutWorkspace creates a managed workspace, or brings it to the
// workspace sent, restoring it when it was deleted.
func (r *Resources) HandlePutWorkspace(ctx context.Context, in PutWorkspaceInput) (route.Response, error) {
	loc := locale.Get(ctx)
	if in.Owner.Locale != nil && !in.Owner.Locale.Valid() {
		restErr := resterrors.NewInvalidRequest(loc.Get("unknown locale"))
		restErr.FieldError("owner.locale", loc.Get("unknown locale"))
		return route.Response{}, restErr
	}
	m, created, err := r.saas.PutWorkspace(ctx, in.ExternalID, saasPkg.WorkspaceSpec{
		Name:  in.Name,
		Slug:  in.Slug,
		Plan:  in.Plan,
		State: repository.WorkspaceState(in.State),
		Owner: saasPkg.OwnerSpec{
			Email:     strings.ToLower(strings.TrimSpace(in.Owner.Email)),
			FirstName: strings.TrimSpace(in.Owner.FirstName),
			LastName:  strings.TrimSpace(in.Owner.LastName),
			Locale:    in.Owner.Locale,
		},
	})
	if err != nil {
		return route.Response{}, workspaceError(loc, err)
	}
	out, err := newWorkspaceOutput(ctx, m)
	if err != nil {
		return route.Response{}, err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return route.Response{StatusCode: status, Response: out}, nil
}

// RegisterPutWorkspaceRoute registers PUT /saas/workspaces/{external_id}.
func (r *Resources) RegisterPutWorkspaceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/workspaces/{external_id}",
		r.HandlePutWorkspace,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace as sent")),
		route.WithResponse(http.StatusCreated, &WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace created")),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The SaaS API is disabled (SaaSDisabled), or the plan has no room for the owner (PlanQuota)",
			),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Slug taken, deleted too long ago to be restored, or created at the same time",
			),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Invalid workspace, unknown plan or invalid owner, or an owner whose email address is outside the workspace's allowed email domains",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Put a SaaS workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Create the workspace the SaaS manages under this identifier, or bring it to the workspace sent, restoring it when it was deleted and not purged yet. Its owner becomes an admin of it: an account is created for an unknown email, and until the owner chooses a password the response gives the link to redirect them to. Naming another owner before then removes the previous one from the workspace. Sending the same workspace again changes nothing. Instance admins cannot change it.",
		)),
	)
}

// HandleGetWorkspace returns a managed workspace.
func (r *Resources) HandleGetWorkspace(ctx context.Context, in WorkspaceInput) (route.Response, error) {
	m, err := r.saas.GetWorkspace(ctx, in.ExternalID)
	if err != nil {
		return route.Response{}, workspaceError(locale.Get(ctx), err)
	}
	out, err := newWorkspaceOutput(ctx, m)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetWorkspaceRoute registers GET /saas/workspaces/{external_id}.
func (r *Resources) RegisterGetWorkspaceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/workspaces/{external_id}",
		r.HandleGetWorkspace,
		route.WithResponse(http.StatusOK, &WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The workspace")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or it was purged")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a SaaS workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The workspace the SaaS manages under this identifier, deleted or not, with its owner, for instance to check it after a call timed out.",
		)),
	)
}

// HandleDeleteWorkspace deletes a managed workspace.
func (r *Resources) HandleDeleteWorkspace(ctx context.Context, in WorkspaceInput) (http.Header, error) {
	if err := r.saas.DeleteWorkspace(ctx, in.ExternalID); err != nil {
		return nil, workspaceError(locale.Get(ctx), err)
	}
	return nil, nil
}

// RegisterDeleteWorkspaceRoute registers DELETE /saas/workspaces/{external_id}.
func (r *Resources) RegisterDeleteWorkspaceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/workspaces/{external_id}",
		r.HandleDeleteWorkspace,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace deleted, or there was none")),
		withDisabledResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a SaaS workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Delete the workspace the SaaS manages under this identifier: its members lose it at once, and its data is purged after the instance's workspaces.purge_days setting. A PUT restores it until then. Nothing happens when there is none.",
		)),
	)
}

// workspaceError maps the errors of the managed workspaces to REST errors.
func workspaceError(loc i18n.Locale, err error) error {
	var nameErr *workspaces.MemberNameError
	switch {
	case errors.Is(err, workspaces.ErrNoSuchWorkspace):
		return resterrors.NewNotFound(loc.Get("no such workspace"))
	case errors.Is(err, workspaces.ErrUsedSlug):
		restErr := resterrors.NewConflict(loc.Get("slug already used"))
		restErr.FieldError("slug", loc.Get("already used"))
		return restErr
	case errors.Is(err, workspaces.ErrInvalidSlug):
		restErr := resterrors.NewInvalidRequest(loc.Get("invalid slug"))
		restErr.FieldError("slug", loc.Get("invalid slug"))
		return restErr
	case errors.Is(err, workspaces.ErrInvalidState):
		restErr := resterrors.NewInvalidRequest(loc.Get("invalid state"))
		restErr.FieldError("state", loc.Get("invalid state"))
		return restErr
	case errors.Is(err, saasPkg.ErrUnknownPlan):
		restErr := resterrors.NewInvalidRequest(loc.Get("unknown plan"))
		restErr.FieldError("plan", loc.Get("unknown plan"))
		return restErr
	case errors.As(err, &nameErr):
		restErr := resterrors.NewInvalidRequest(loc.Get("invalid owner names"))
		restErr.FieldError("owner", loc.Get("invalid owner names"))
		return restErr
	case errors.Is(err, workspaces.ErrRestoreTooLate):
		return resterrors.NewConflict(loc.Get("the workspace was deleted too long ago to be restored"))
	case errors.Is(err, workspaces.ErrUsedExternalID):
		return resterrors.NewConflict(loc.Get("the workspace was created at the same time: try again"))
	case errors.Is(err, workspaces.ErrQuota):
		return resterrors.NewPlanQuota()
	case errors.Is(err, workspaces.ErrEmailDomainNotAllowed):
		restErr := resterrors.NewInvalidRequest(
			loc.Get("the owner's email address is not in a domain the workspace allows"),
		)
		restErr.FieldError("owner", loc.Get("not in a domain the workspace allows"))
		return restErr
	default:
		return fmt.Errorf("failed to manage the workspace: %w", err)
	}
}
