package oauth

import (
	"net/url"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// ClientOutput is an app asking for, or having, access.
type ClientOutput struct {
	Name    string  `description:"Name of the app"                                                                                                                                                             json:"name"          validate:"required"`
	URI     *string `description:"The client's site"                                                                                                                                                           json:"uri,omitempty"`
	LogoURI *string `description:"The app's logo, served by the API (GET /oauth/clients/{id}/logo, its v parameter changing with the logo), never the URL the app registered; null when it has no usable logo" json:"logo_uri"`
}

// WorkspaceOutput is the workspace a request is for.
type WorkspaceOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
	Slug string     `json:"slug" validate:"required"`
}

// RequestOutput is an authorization request, for the consent page.
type RequestOutput struct {
	ID                string          `json:"id"                           validate:"required"`
	Client            ClientOutput    `json:"client"                       validate:"required"`
	RedirectHost      string          `json:"redirect_host"                validate:"required"                      description:"Host the browser is sent back to"`
	Resource          string          `json:"resource"                     validate:"required"                      description:"What the app asks to reach: mcp, the MCP server"`
	Scopes            []string        `json:"scopes"                       validate:"required"                      description:"Requested scopes of the resource, such as mcp:read and mcp:write"`
	Workspace         WorkspaceOutput `json:"workspace"                    validate:"required"`
	Available         bool            `json:"available"                                                             description:"Whether the resource can be used on this workspace now"`
	UnavailableReason *string         `json:"unavailable_reason,omitempty" validate:"omitempty,oneof=plan disabled" description:"Why not, when available is false"`
}

// AnswerOutput tells where to send the browser.
type AnswerOutput struct {
	RedirectURL string `description:"Where to send the browser (the client)" json:"redirect_url" validate:"required"`
}

// GrantOutput is an app the caller connected to the session workspace.
type GrantOutput struct {
	ID         types.IDV7   `json:"id"           validate:"required"`
	Client     ClientOutput `json:"client"       validate:"required"`
	Resource   string       `json:"resource"     validate:"required" description:"What the app reaches: mcp, the MCP server"`
	Scopes     []string     `json:"scopes"       validate:"required" description:"Granted scopes of the resource, such as mcp:read and mcp:write"`
	CreatedAt  time.Time    `json:"created_at"   validate:"required"`
	LastUsedAt *time.Time   `json:"last_used_at"`
	Calls30d   int64        `json:"calls_30d"    validate:"min=0"    description:"Calls over the last 30 days"`
}

// GrantsListOutput lists the caller's grants.
type GrantsListOutput struct {
	List []GrantOutput `json:"list" validate:"required"`
}

// CallTargetOutput is what a call acted on.
type CallTargetOutput struct {
	Type  string `json:"type"  validate:"required" description:"Kind of object, as the resource names them (for MCP: task, project, project_group, document, event, calendar, channel, message, form, reminder or notification)"`
	ID    string `json:"id"    validate:"required"`
	Label string `json:"label" validate:"required"`
}

// CallOutput is a call made with a grant: an MCP tool call.
type CallOutput struct {
	ID           types.IDV7        `json:"id"            validate:"required"`
	Tool         string            `json:"tool"          validate:"required"                                    description:"What was called: the name of an MCP tool"`
	Outcome      string            `json:"outcome"       validate:"required,oneof=ok error denied rate_limited"`
	ErrorMessage *string           `json:"error_message"                                                        description:"Why the call failed, when it did"`
	Target       *CallTargetOutput `json:"target"                                                               description:"What the call acted on, if anything"`
	DurationMS   int64             `json:"duration_ms"   validate:"min=0"`
	CreatedAt    time.Time         `json:"created_at"    validate:"required"`
}

// CallsListOutput lists a grant's calls.
type CallsListOutput struct {
	List []CallOutput `json:"list" validate:"required"`
}

// getClientOutput is a client, with the URL of its logo on the API.
func getClientOutput(c module.Client, publicURL string) ClientOutput {
	out := ClientOutput{Name: c.Name}
	if c.URI != "" {
		out.URI = new(c.URI)
	}
	if c.LogoHash != "" {
		out.LogoURI = new(viaapprest.ClientLogoURI(publicURL, c.ID, c.LogoHash))
	}
	return out
}

func getRequestOutput(
	r module.Request,
	c module.Client,
	ws workspaces.Workspace,
	a module.Availability,
	publicURL string,
) RequestOutput {
	out := RequestOutput{
		ID:           r.ID,
		Client:       getClientOutput(c, publicURL),
		RedirectHost: redirectHost(r.RedirectURI),
		Resource:     r.Resource,
		Scopes:       scopeStrings(r.Scopes),
		Workspace:    WorkspaceOutput{ID: ws.ID(), Name: ws.Name(), Slug: ws.Slug()},
		Available:    a.Available,
	}
	if !a.Available {
		out.UnavailableReason = new(a.Reason)
	}
	return out
}

func getGrantOutput(g module.GrantInfo, publicURL string) GrantOutput {
	return GrantOutput{
		ID:         g.ID,
		Client:     getClientOutput(g.ClientInfo, publicURL),
		Resource:   g.Resource,
		Scopes:     scopeStrings(g.Scopes),
		CreatedAt:  g.CreatedAt,
		LastUsedAt: g.LastUsedAt,
		Calls30d:   g.Calls30d,
	}
}

func getCallOutput(c module.Call) CallOutput {
	out := CallOutput{
		ID: c.ID, Tool: c.Tool, Outcome: c.Outcome, ErrorMessage: db.ToStringPTR(db.NullString(c.ErrorMessage)),
		DurationMS: c.Duration.Milliseconds(), CreatedAt: c.CreatedAt,
	}
	if c.Target != nil {
		out.Target = &CallTargetOutput{Type: c.Target.Type, ID: c.Target.ID, Label: c.Target.Label}
	}
	return out
}

// redirectHost is the host the browser goes back to: for an app's own
// scheme (cursor://...), the scheme, which names the app.
func redirectHost(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	if (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		return u.Hostname()
	}
	return u.Scheme
}

func scopeStrings(scopes []module.Scope) []string {
	out := make([]string, len(scopes))
	for i, s := range scopes {
		out[i] = string(s)
	}
	return out
}
