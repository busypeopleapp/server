package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// HandlePatchID handles updating a workspace by its identifier.
func (r *Resources) HandlePatchID(ctx context.Context, in PatchIDInput) (route.Response, error) {
	loc := locale.Get(ctx)

	ws, err := r.ws.Get(ctx, in.ID)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("no such workspace"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get workspace: %w", err)
	}
	if ws.ExternalID() != nil {
		return route.Response{}, resterrors.NewSaaSManaged()
	}

	updateParams := workspaces.UpdateParams{
		Description: in.Description,
		Locale:      in.Locale,
		Admin:       authctx.GetUserID(ctx),
	}

	if in.Name != "" {
		updateParams.Name = &in.Name
	}
	if in.Slug != "" {
		if err = r.slugAvailable(ctx, in.Slug); err != nil {
			return route.Response{}, err
		}
		updateParams.Slug = &in.Slug
	}
	if in.Plan.Valid {
		updateParams.Plan = in.Plan
	}
	if in.RemovePlan {
		updateParams.RemovePlan = true
	}
	if in.Storage.Valid {
		updateParams.Storage = in.Storage
	}
	if in.State != "" {
		updateParams.State = new(repository.WorkspaceState(in.State))
	}

	ws, err = r.ws.Update(ctx, ws.ID(), updateParams)
	if err != nil {
		switch {
		case errors.Is(err, workspaces.ErrInvalidStorage):
			restErr := resterrors.NewInvalidRequest()
			restErr.FieldError("storage", loc.Get("storage does not exist"))
			return route.Response{}, restErr
		case errors.Is(err, workspaces.ErrInvalidLocale):
			restErr := resterrors.NewInvalidRequest(loc.Get("unknown locale"))
			restErr.FieldError("locale", loc.Get("unknown locale"))
			return route.Response{}, restErr
		case errors.Is(err, workspaces.ErrInvalidSlug):
			restErr := resterrors.NewInvalidRequest()
			restErr.FieldError("slug", loc.Get("slug is not valid"))
			return route.Response{}, restErr
		case errors.Is(err, workspaces.ErrUsedSlug):
			restErr := resterrors.NewConflict()
			restErr.FieldError("slug", loc.Get("slug is already taken"))
			return route.Response{}, restErr
		case errors.Is(err, workspaces.ErrStorageAlreadySet):
			restErr := resterrors.NewConflict()
			restErr.FieldError("storage", loc.Get("workspace already has a storage"))
			return route.Response{}, restErr
		}
		return route.Response{}, fmt.Errorf("failed to update workspace: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   r.getAdminWorkspaceOutput(ctx, ws),
	}, nil
}

//go:generate bptool inputs -in $GOFILE

// RegisterPatchIDRoute registers the PATCH /{id} route on the REST server.
func (r *Resources) RegisterPatchIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{id}",
		r.HandlePatchID,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated workspace information"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewSaaSManaged(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The SaaS manages the workspace"),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace"),
		),
		route.WithResponse(
			http.StatusConflict,
			resterrors.NewConflict(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Slug is already used or storage is already set"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewInvalidRequest(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid slug, or unknown storage or locale"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update workspace")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Update some workspace properties. A workspace the SaaS manages cannot be changed here.",
			),
		),
	)
}

// slugAvailable returns a conflict when a workspace already has `slug`.
func (r *Resources) slugAvailable(ctx context.Context, slug string) error {
	_, err := r.ws.GetBySlug(ctx, slug)
	if err == nil {
		restErr := resterrors.NewConflict()
		restErr.FieldError("slug", locale.Get(ctx).Get("slug is already taken"))
		return restErr
	}
	if !errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return fmt.Errorf("failed to get workspace: %w", err)
	}
	return nil
}
