package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

// HandleGetBySlug handles retrieving a workspace by its slug, with how to
// sign in to it.
func (r *Resources) HandleGetBySlug(ctx context.Context, in GetBySlugInput) (route.Response, error) {
	ws, err := r.ws.GetBySlug(ctx, in.Slug)
	if err != nil {
		return r.getWSResponse(ctx, ws, err)
	}
	signIn, err := r.signIn(ctx, ws.ID())
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response: WorkspaceBySlugOutput{
			WorkspaceOutput: r.getWorkspaceOutput(ctx, ws),
			SignIn:          signIn,
		},
	}, nil
}

//go:generate bptool inputs -in $GOFILE

// RegisterGetBySlugRoute registers the GET /by_slug/{slug} route on the REST server.
func (r *Resources) RegisterGetBySlugRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/by_slug/{slug}",
		r.HandleGetBySlug,
		route.WithResponse(
			http.StatusOK,
			&WorkspaceBySlugOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace information, with how to sign in to it"),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace does not exists or is disabled"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get workspace by slug")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Get workspace information by providing its slug. sign_in lists the sign-in methods its login page offers, in display order",
			),
		),
	)
}

// signIn lists how to sign in to a workspace: the password, and the
// social providers the instance and the workspace offer. The workspace's
// own connections come with their methods.
func (r *Resources) signIn(ctx context.Context, workspace types.IDV7) (SignInOutput, error) {
	password, err := r.signin.PasswordAllowed(ctx, workspace)
	if err != nil {
		return SignInOutput{}, fmt.Errorf("failed to read the sign-in methods: %w", err)
	}
	providers, err := r.signin.WorkspaceProviders(ctx, workspace)
	if err != nil {
		return SignInOutput{}, fmt.Errorf("failed to read the sign-in providers: %w", err)
	}
	out := SignInOutput{
		Password:    password,
		Providers:   make([]SignInProviderOutput, 0, len(providers)),
		Connections: []SignInConnectionOutput{},
	}
	for _, p := range providers {
		out.Providers = append(out.Providers, SignInProviderOutput{
			ID:       p,
			Name:     signinPkg.ProviderName(p),
			StartURL: r.signin.StartURL(p, workspace),
		})
	}
	conns, err := r.signin.WorkspaceConnections(ctx, workspace)
	if err != nil {
		return SignInOutput{}, fmt.Errorf("failed to read the identity providers: %w", err)
	}
	for _, c := range conns {
		out.Connections = append(out.Connections, SignInConnectionOutput{
			ID: c.ID.String(), Kind: c.Kind, Name: c.Name, StartURL: c.StartURL,
		})
	}
	return out, nil
}
