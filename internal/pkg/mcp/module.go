// Package mcp is the MCP server of each workspace, at `/mcp/<slug>`: a
// protected resource of the OAuth authorization server (package oauth),
// which members connect AI apps (Claude, ChatGPT, Cursor...) to. It
// serves the Model Context Protocol over Streamable HTTP, statelessly, with
// tools on the workspace's projects, documents, calendars, channels and
// notifications, as the user and within the scopes they approved. See
// README.md.
package mcp

import (
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/oauthserver"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/version"
)

// MaxRequestBody is the largest request the MCP server reads, in bytes:
// room for upload_file's content (MaxInlineUpload), in base64, and the
// JSON around it.
const MaxRequestBody = 8 << 20

// Module is the fx module of the MCP server.
var Module = fx.Module("mcp",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*oauth.Instance),
			new(*oauthserver.Handler),
			new(*viaapprest.Resolver),
			new(*settings.Instance),
			new(*workspacesettings.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
			new(*projects.Instance),
			new(*labels.Instance),
			new(*documents.Instance),
			new(*calendars.Instance),
			new(*chats.Instance),
			new(*notifications.Instance),
			new(*customemoji.Instance),
			new(*guests.Instance),
			new(*files.Instance),
		),
	)),
	fx.Invoke(register),
)

// Handler serves the MCP server of each workspace.
type Handler struct {
	oauth             OAuth
	metadata          Metadata
	marks             Marks
	settings          Settings
	workspaceSettings WorkspaceSettings
	users             Users
	workspaces        Workspaces
	projects          Projects
	labels            Labels
	documents         Documents
	calendars         Calendars
	chats             Chats
	notifications     Notifications
	emoji             Emoji
	guests            Guests
	files             Files
	db                db.Handler
	cache             cachestore.Storer
	logger            *zap.Logger
	// publicURL is where the API is reached, for upload links.
	publicURL string
	// tools are the names of the registered tools: the only values of the
	// tool label of the metrics.
	tools map[string]struct{}
	// full serves a grant with mcp:write, read one without: it does not
	// even list the tools that change things.
	full, read *sdk.StreamableHTTPHandler
}

// New creates the MCP server, with its tools. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	o OAuth,
	md Metadata,
	mk Marks,
	s Settings,
	ws WorkspaceSettings,
	u Users,
	w Workspaces,
	p Projects,
	l Labels,
	d Documents,
	cal Calendars,
	ch Chats,
	n Notifications,
	em Emoji,
	g Guests,
	f Files,
	database db.Handler,
	cache cachestore.Storer,
	logger *zap.Logger,
	restCfg rest.Config,
) *Handler {
	h := &Handler{
		oauth:             o,
		metadata:          md,
		marks:             mk,
		settings:          s,
		workspaceSettings: ws,
		users:             u,
		workspaces:        w,
		projects:          p,
		labels:            l,
		documents:         d,
		calendars:         cal,
		chats:             ch,
		notifications:     n,
		emoji:             em,
		guests:            g,
		files:             f,
		db:                database,
		cache:             cache,
		logger:            log.ComponentLogger(logger, "mcp"),
		publicURL:         strings.TrimSuffix(restCfg.PublicURL, "/"),
		tools:             map[string]struct{}{},
	}
	full, read := newServer(), newServer()
	h.registerTools(full, read)
	opts := &sdk.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, DisableLocalhostProtection: true, MaxRequestBodyBytes: MaxRequestBody,
	}
	h.full = sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return full }, opts)
	h.read = sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return read }, opts)
	return h
}

// newServer creates an MCP server, without tools.
func newServer() *sdk.Server {
	return sdk.NewServer(&sdk.Implementation{
		Name:    "busypeople",
		Title:   "BusyPeople",
		Version: version.Semver(),
	}, &sdk.ServerOptions{
		Instructions: "Tools on a BusyPeople workspace: its projects and tasks, documents, calendars, " +
			"public channels, and the user's reminders and notifications, acting as the user who connected this " +
			"app.\n\n" + PlanningGuide + "\n\n" + MarkdownGuide,
		// No listChanged: without sessions, a change of the tool list can't
		// be notified. Logging is what the SDK advertises by default, which
		// setting Capabilities replaces.
		Capabilities: &sdk.ServerCapabilities{
			//nolint:staticcheck // Deprecated (SEP-2577), but still advertised, as by the SDK.
			Logging: &sdk.LoggingCapabilities{},
			Tools:   &sdk.ToolCapabilities{},
		},
	})
}

// register serves the MCP server from the API server, outside its REST
// pipeline.
func register(h *Handler, server *rest.Server) {
	server.AddRawPrefix(Path, h)
}
