package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetRequest reads an authorization request of the session
// workspace, for the consent page.
func (r *Resources) HandleGetRequest(ctx context.Context, in RequestInput) (route.Response, error) {
	req, c, err := r.oauth.Request(ctx, in.ID)
	if err != nil {
		return route.Response{}, requestError(ctx, err)
	}
	if req.Workspace != in.WorkspaceID {
		return route.Response{}, requestError(ctx, module.ErrOtherWorkspace)
	}
	a, err := r.oauth.Availability(ctx, req.Resource, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to check whether %s is available: %w", req.Resource, err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getRequestOutput(req, c, in.Workspace, a, r.publicURL),
	}, nil
}

// HandleAnswerRequest approves (with the chosen scopes) or denies an
// authorization request, and tells where to send the browser.
func (r *Resources) HandleAnswerRequest(ctx context.Context, in AnswerInput) (route.Response, error) {
	var scopes []module.Scope
	if in.Approve && in.Scopes != nil {
		scopes = make([]module.Scope, len(in.Scopes))
		for i, s := range in.Scopes {
			scopes[i] = module.Scope(s)
		}
	}
	redirect, err := r.oauth.Answer(ctx, module.AnswerParams{
		ID: in.ID, Workspace: in.WorkspaceID, User: in.Session.User, Approve: in.Approve, Scopes: scopes,
	})
	if err != nil {
		return route.Response{}, requestError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: AnswerOutput{RedirectURL: redirect}}, nil
}

// RegisterRequestRoutes registers the authorization request routes.
func (r *Resources) RegisterRequestRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/requests/{id}", r.HandleGetRequest,
		route.WithResponse(http.StatusOK, &RequestOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The request")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The request belongs to another workspace")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such request, or it expired")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an authorization request")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The pending authorization request an app (such as an MCP client) started (kept 10 minutes), for the consent page.",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/requests/{id}",
		r.HandleAnswerRequest,
		route.WithAllowedInReadOnly(),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&AnswerOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Where to send the browser"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The request belongs to another workspace, or what it asks for is unavailable",
			),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such request, or it expired")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The request was already answered")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Answer an authorization request")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Approves (with the chosen scopes) or denies the request, and gives the URL to send the browser back to the client.",
		)),
	)
}

// requestError maps the errors of an authorization request.
func requestError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrNoSuchRequest):
		return resterrors.NewNotFound(loc.Get("no such request, or it expired"))
	case errors.Is(err, module.ErrOtherWorkspace):
		return resterrors.NewForbidden(loc.Get("the request belongs to another workspace"))
	case errors.Is(err, module.ErrUnavailable):
		return resterrors.NewForbidden(loc.Get("apps cannot be connected to this workspace now"))
	case errors.Is(err, module.ErrRequestAnswered):
		return resterrors.NewConflict(loc.Get("the request was already answered"))
	case errors.Is(err, module.ErrInvalidScope):
		e := resterrors.NewInvalidRequest()
		e.FieldError("scopes", loc.Get("among the requested scopes, with the base scope (mcp:read for MCP)"))
		return e
	case errors.Is(err, module.ErrInvalidClient):
		return resterrors.NewNotFound(loc.Get("no such request, or it expired"))
	default:
		return fmt.Errorf("failed to handle an authorization request: %w", err)
	}
}
