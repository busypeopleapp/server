package oauthserver

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// OAuth is the subset of the authorization server used by the endpoints.
type OAuth interface {
	RegisterClient(ctx context.Context, params oauth.RegisterParams) (oauth.Client, string, error)
	Authorize(ctx context.Context, params oauth.AuthorizeParams) (oauth.Request, oauth.Client, error)
	ConsentURL(ctx context.Context, r oauth.Request) (string, error)
	Exchange(ctx context.Context, params oauth.ExchangeParams) (oauth.Tokens, error)
	Refresh(ctx context.Context, params oauth.RefreshParams) (oauth.Tokens, error)
}

// Integrations is the subset of the integrations handler used by the
// token endpoint, for the client credentials of integrations.
type Integrations interface {
	IssueToken(ctx context.Context, workspace types.IDV7, clientID, secret string) (integrations.Token, error)
}

// Workspaces is the subset of the workspaces handler used by the endpoints.
type Workspaces interface {
	GetBySlug(ctx context.Context, slug string, tx ...pgx.Tx) (workspaces.Workspace, error)
}
