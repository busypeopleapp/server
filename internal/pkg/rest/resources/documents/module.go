// Package documents handles the documents base for the Rest server: the
// folder tree, pages and their links, and the versions of documents. See
// README.md.
package documents

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/customemoji"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/workspaces"
)

const (
	// ResourceID is the REST resource identifier for documents.
	ResourceID = "documents"
)

// Module is the fx module for the documents resource.
var Module = fx.Module("rest/routes/documents",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*docsModule.Instance),
			new(*projects.Instance),
			new(*workspaces.Instance),
			new(*groups.Instance),
			new(*chats.Instance),
			new(*calendars.Instance),
			new(*files.Instance),
			new(*customemoji.Instance),
			new(*gotenberg.Instance),
			new(*renders.Instance),
			new(*viaapprest.Resolver),
			new(*guests.Instance),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the documents REST resource
// handlers.
type Resources struct {
	documents Documents
	projects  Projects
	members   Members
	groups    Groups
	chats     Chats
	calendars Calendars
	files     Files
	emoji     CustomEmoji
	pdf       PDF
	renders   Renders
	apps      Apps
	guests    Guests
	logger    *zap.Logger
}

// New creates a new Resources instance. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(
	documents Documents,
	p Projects,
	members Members,
	g Groups,
	c Chats,
	cal Calendars,
	f Files,
	emoji CustomEmoji,
	pdf PDF,
	drawer Renders,
	apps Apps,
	invitations Guests,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		documents: documents,
		projects:  p,
		members:   members,
		groups:    g,
		chats:     c,
		calendars: cal,
		files:     f,
		emoji:     emoji,
		pdf:       pdf,
		renders:   drawer,
		apps:      apps,
		guests:    invitations,
		logger:    log.ComponentLogger(logger, "rest", "routes", "documents"),
	}
}

// registerRoutes registers the documents routes. The router takes the
// first route whose path matches, so the document routes, whose
// `/{document_id}` matches any single segment, come last: registered
// earlier, they would read `/labels`, `/trash` or `/search` as an id.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterTreeRoutes(server)
	r.RegisterResolveRoute(server)
	r.RegisterRenderRoutes(server)
	r.RegisterFolderRoutes(server)
	r.RegisterPropertyRoutes(server)
	r.RegisterLabelRoutes(server)
	r.RegisterLinkRoutes(server)
	r.RegisterAccessRoutes(server)
	r.RegisterGuestRoutes(server)
	r.RegisterVersionRoutes(server)
	r.RegisterLiveRoutes(server)
	r.RegisterCollabRoutes(server)
	r.RegisterCommentRoutes(server)
	r.RegisterHistoryRoutes(server)
	r.RegisterNavigationRoutes(server)
	r.RegisterSearchRoutes(server)
	r.RegisterTemplateRoutes(server)
	r.RegisterImportRoutes(server)
	r.RegisterExportRoutes(server)
	r.RegisterReminderRoutes(server)
	r.RegisterStartHereRoutes(server)
	r.RegisterTeamStartHereRoutes(server)
	r.RegisterDocumentRoutes(server)
}
