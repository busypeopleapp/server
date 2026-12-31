package oauth

import (
	"context"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Limits of a recorded call.
const (
	maxErrorMessageLength = 500
	maxTargetLabelLength  = 200
)

// GrantInfo is a grant as its user sees it: with its client (and the hash
// of its logo, [Client.LogoHash]) and its calls of the last 30 days.
type GrantInfo struct {
	Grant

	ClientInfo Client
	Calls30d   int64
}

// Target is what a call acted on.
type Target struct {
	// Type is the kind of object, as the resource names them (for MCP:
	// task, project, project_group, document, event, calendar, channel,
	// message, form, reminder or notification).
	Type  string
	ID    string
	Label string
}

// Call is a call a client made to a resource with a grant (an MCP tool
// call), without its arguments nor results.
type Call struct {
	ID           types.IDV7
	Tool         string
	Outcome      string
	ErrorMessage string
	Target       *Target
	Duration     time.Duration
	CreatedAt    time.Time
}

// CallParams records a call made with an access token, to the resource of
// its grant.
type CallParams struct {
	Access Access
	// Tool is what was called (an MCP tool).
	Tool     string
	Outcome  string
	ErrorMsg string
	Target   *Target
	Duration time.Duration
}

// Grants returns the grants of a user in a workspace, newest first.
func (i *Instance) Grants(ctx context.Context, workspace, user types.IDV7) ([]GrantInfo, error) {
	rows, err := i.db.Read().GetRepository().SelectOAuthGrants(ctx, &repository.SelectOAuthGrantsParams{
		Workspace: workspace, UserID: user,
	})
	if err != nil {
		i.logger.Warn("failed to list oauth grants", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]GrantInfo, len(rows))
	for k, r := range rows {
		out[k] = GrantInfo{
			Grant:      grantFromDB(&r.OauthGrant),
			ClientInfo: clientFromDB(&r.OauthClient),
			Calls30d:   r.Calls30d,
		}
		i.withLogo(&out[k].ClientInfo, r.LogoSource.Valid, r.LogoSource.String, r.LogoHash, r.LogoFetchedAt.Time)
	}
	return out, nil
}

// RevokeGrant revokes a grant of a user in a workspace, with its tokens:
// its client loses access at once. Its calls stay until the retention
// cleaner deletes them.
func (i *Instance) RevokeGrant(ctx context.Context, workspace, user, id types.IDV7) error {
	n, err := i.db.Write().GetRepository().DeleteUserOAuthGrant(ctx, &repository.DeleteUserOAuthGrantParams{
		ID: id, Workspace: workspace, UserID: user,
	})
	if err != nil {
		i.logger.Warn("failed to revoke an oauth grant", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchGrant
	}
	ServerGrantsRevokedTotal.Inc()
	return nil
}

// Calls returns a page of the calls made with a grant of a user in a
// workspace, newest first, and their total.
func (i *Instance) Calls(
	ctx context.Context,
	workspace, user, grant types.IDV7,
	limit, offset int32,
) ([]Call, int64, error) {
	g, err := i.db.Read().GetRepository().SelectOAuthGrant(ctx, grant)
	if db.IsErrNotFound(err) || (err == nil && (g.Workspace != workspace || g.User != user)) {
		return nil, 0, ErrNoSuchGrant
	}
	if err != nil {
		return nil, 0, db.Error(err)
	}
	rows, err := i.db.Read().GetRepository().SelectOAuthCalls(ctx, &repository.SelectOAuthCallsParams{
		GrantID: grant, RowLimit: limit, RowOffset: offset,
	})
	if err != nil {
		i.logger.Warn("failed to list oauth calls", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]Call, len(rows))
	var total int64
	for k, r := range rows {
		total = r.FullCount
		out[k] = Call{
			ID: r.ID, Tool: r.Tool, Outcome: r.Outcome, ErrorMessage: db.ToString(r.ErrorMessage),
			Duration: time.Duration(r.DurationMs) * time.Millisecond, CreatedAt: r.CreatedAt,
		}
		if r.TargetType.Valid {
			out[k].Target = &Target{
				Type: r.TargetType.String, ID: db.ToString(r.TargetID), Label: db.ToString(r.TargetLabel),
			}
		}
	}
	return out, total, nil
}

// RecordCall records a call: never its arguments nor results.
// Failures are logged, not returned: the call happened.
func (i *Instance) RecordCall(ctx context.Context, p CallParams) {
	params := &repository.InsertOAuthCallParams{
		GrantID:      types.NewNullIDV7FromIDV7(&p.Access.Grant.ID),
		UserID:       p.Access.Grant.User,
		Workspace:    p.Access.Grant.Workspace,
		Client:       types.NewNullIDV7FromIDV7(&p.Access.Grant.Client),
		Resource:     p.Access.Grant.Resource,
		Tool:         p.Tool,
		Outcome:      p.Outcome,
		ErrorMessage: db.NullString(truncate(p.ErrorMsg, maxErrorMessageLength)),
		DurationMs:   int32(min(p.Duration.Milliseconds(), int64(1<<31-1))),
	}
	if p.Target != nil {
		params.TargetType = db.NullString(p.Target.Type)
		params.TargetID = db.NullString(p.Target.ID)
		params.TargetLabel = db.NullString(truncate(p.Target.Label, maxTargetLabelLength))
	}
	if err := i.db.Write().GetRepository().InsertOAuthCall(ctx, params); err != nil {
		i.logger.Warn("failed to record an oauth call", zap.Error(err))
	}
}

// clientByID returns a client by its row id.
func (i *Instance) clientByID(ctx context.Context, id types.IDV7) (Client, error) {
	row, err := i.db.Read().GetRepository().SelectOAuthClient(ctx, id)
	if db.IsErrNotFound(err) {
		return Client{}, ErrInvalidClient
	}
	if err != nil {
		return Client{}, db.Error(err)
	}
	return clientFromDB(row), nil
}

func grantFromDB(r *repository.OauthGrant) Grant {
	return Grant{
		ID: r.ID, Client: r.Client, User: r.User, Workspace: r.Workspace, Resource: r.Resource,
		Scopes:    toScopes(r.Scopes),
		CreatedAt: r.CreatedAt, LastUsedAt: db.ToTimePTR(r.LastUsedAt),
	}
}

// truncate cuts a text to n characters.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
