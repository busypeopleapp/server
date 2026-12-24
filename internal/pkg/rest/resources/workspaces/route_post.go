package workspaces

import (
	"context"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// HandlePost handles creating a new workspace.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	loc := locale.Get(ctx)
	if in.NoStorage && in.Storage.Valid {
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("no_storage", loc.Get("give a storage or none, not both"))
		return route.Response{}, restErr
	}
	ws, err := r.ws.Create(ctx, workspaces.CreateParams{
		Name:        in.Name,
		Description: in.Description,
		Slug:        in.Slug,
		Plan:        in.Plan,
		Storage:     in.Storage,
		NoStorage:   in.NoStorage,
		Locale:      in.Locale,
		Admin:       authctx.GetUserID(ctx),
	})

	var restErr *resterrors.Error
	switch {
	case errors.Is(err, workspaces.ErrInvalidSlug):
		restErr = resterrors.NewInvalidRequest()
		restErr.FieldError("slug", loc.Get("slug is not valid"))
	case errors.Is(err, workspaces.ErrUsedSlug):
		restErr = resterrors.NewConflict()
		restErr.FieldError("slug", loc.Get("slug is already taken"))
	case errors.Is(err, workspaces.ErrInvalidStorage):
		restErr = resterrors.NewInvalidRequest()
		restErr.FieldError("storage", loc.Get("storage does not exist"))
	case errors.Is(err, workspaces.ErrInvalidLocale):
		restErr = resterrors.NewInvalidRequest(loc.Get("unknown locale"))
		restErr.FieldError("locale", loc.Get("unknown locale"))
	case err != nil:
		r.logger.Warn("failed to create workspace", zap.Error(err))
		restErr = resterrors.NewServer()
	}
	if restErr != nil {
		return route.Response{}, restErr
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   r.getAdminWorkspaceOutput(ctx, ws),
	}, nil
}

//go:generate bptool inputs -in $GOFILE

// RegisterPostRoute registers the POST route on the REST server.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created workspace information"),
		),
		route.WithResponse(
			http.StatusConflict,
			resterrors.NewConflict(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Slug is already used"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewInvalidRequest(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Invalid slug, unknown storage or locale, or a storage given with no_storage",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create workspace")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Create a new workspace"),
		),
	)
}
