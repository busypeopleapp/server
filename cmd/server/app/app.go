// Package app holds the fx modules of each mode of the server binary, apart
// from main so that tests can validate their dependency graphs.
package app

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/appversions"
	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/broker"
	brokerCleaner "busypeople.tech/server/internal/pkg/broker/cleaner"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/caldav"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/health/healthsettings"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/initialization"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/integrations/botviews"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	mailingHandlers "busypeople.tech/server/internal/pkg/mailing/handlers"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/memberpictures"
	"busypeople.tech/server/internal/pkg/mermaid"
	"busypeople.tech/server/internal/pkg/metrics/exportersettings"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/oauthserver"
	"busypeople.tech/server/internal/pkg/onboarding"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/internal/pkg/realtime"
	realtimeChanges "busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/appversion"
	authMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/cors"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	saasMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/saas"
	wsMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	calendarsResource "busypeople.tech/server/internal/pkg/rest/resources/calendars"
	callBotsResource "busypeople.tech/server/internal/pkg/rest/resources/callbots"
	callNodesResource "busypeople.tech/server/internal/pkg/rest/resources/callnodes"
	chatsResource "busypeople.tech/server/internal/pkg/rest/resources/chats"
	documentsResource "busypeople.tech/server/internal/pkg/rest/resources/documents"
	e2eeResource "busypeople.tech/server/internal/pkg/rest/resources/e2ee"
	exportsResource "busypeople.tech/server/internal/pkg/rest/resources/exports"
	filesResource "busypeople.tech/server/internal/pkg/rest/resources/files"
	guestResource "busypeople.tech/server/internal/pkg/rest/resources/guest"
	guestsResource "busypeople.tech/server/internal/pkg/rest/resources/guests"
	homeResource "busypeople.tech/server/internal/pkg/rest/resources/home"
	identitiesResource "busypeople.tech/server/internal/pkg/rest/resources/identities"
	integrationsResource "busypeople.tech/server/internal/pkg/rest/resources/integrations"
	licencesResource "busypeople.tech/server/internal/pkg/rest/resources/licences"
	mfaResource "busypeople.tech/server/internal/pkg/rest/resources/mfa"
	"busypeople.tech/server/internal/pkg/rest/resources/monitoring"
	notificationsResource "busypeople.tech/server/internal/pkg/rest/resources/notifications"
	oauthResource "busypeople.tech/server/internal/pkg/rest/resources/oauth"
	plansResource "busypeople.tech/server/internal/pkg/rest/resources/plans"
	projectGroupsResource "busypeople.tech/server/internal/pkg/rest/resources/projectgroups"
	projectsResource "busypeople.tech/server/internal/pkg/rest/resources/projects"
	realtimeResource "busypeople.tech/server/internal/pkg/rest/resources/realtime"
	saasResource "busypeople.tech/server/internal/pkg/rest/resources/saas"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	settingsResource "busypeople.tech/server/internal/pkg/rest/resources/settings"
	sfuResource "busypeople.tech/server/internal/pkg/rest/resources/sfu"
	signinResource "busypeople.tech/server/internal/pkg/rest/resources/signin"
	storagesResource "busypeople.tech/server/internal/pkg/rest/resources/storages"
	usersResource "busypeople.tech/server/internal/pkg/rest/resources/users"
	validationsResource "busypeople.tech/server/internal/pkg/rest/resources/validations"
	wsResource "busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/runner"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/sfu/embedded"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspacepurge"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Server is the API server, mode without argument: the logger, then the
// core and server modules in a scope whose logs carry `server: rest`, and,
// with embeddedSFU (SFU_EMBEDDED), the SFU in one whose logs carry
// `server: sfu`.
func Server(embeddedSFU bool) []fx.Option {
	restScope := []fx.Option{log.Server(log.ServerREST)}
	restScope = append(restScope, coreModules()...)
	restScope = append(restScope, serverModules()...)
	modules := logger()
	modules = append(modules,
		fx.StopTimeout(runner.StopTimeout),
		fx.Module("server.rest", restScope...),
		// Out of the modules, whose hooks come first: it is the last hook to
		// start, so the first to stop.
		fx.Invoke(broker.DrainOnStop),
	)
	if embeddedSFU {
		modules = append(modules, fx.Module("server.sfu",
			log.Server(log.ServerSFU),
			embedded.Module,
			sfuResource.Module,
		))
	}
	return modules
}

// Init is the init mode, the instance initialization: the logger, the core
// modules and the init ones.
func Init() []fx.Option {
	modules := logger()
	modules = append(modules, coreModules()...)
	return append(modules, initModules()...)
}

// logger starts every mode: fx's own logs off, and the zap logger.
func logger() []fx.Option {
	return []fx.Option{
		// Will be later assigned to zap
		fx.NopLogger,
		log.Module,
	}
}

// coreModules are the modules every mode runs: the infrastructure
// (database, cache, broker, storage, i18n, metrics, mailing; the logger is
// set up by logger) and the domains (workspaces, projects, documents,
// files...) the modes build on. A domain whose background jobs only the API
// server should run goes in serverModules instead, and so does one that
// depends on a server module (customemoji, guests and calendars need chats): TestModes fails
// otherwise. Keep the list sorted.
func coreModules() []fx.Option {
	return []fx.Option{
		adminlogs.Module,
		authPkg.Module,
		broker.Module,
		brokerCleaner.Module,
		cachestore.Module,
		callnodes.Module,
		db.Module,
		documents.Module,
		exportersettings.Module(),
		files.Module,
		geoip.Module,
		gotenberg.Module,
		groups.Module,
		health.Module,
		healthsettings.Module,
		i18n.Module,
		integrationevents.Module,
		invitations.Module,
		labels.Module,
		mailing.Module,
		mailingHandlers.Module,
		memberpictures.Module,
		mermaid.Module,
		mfa.Module,
		notifications.Module,
		oauth.Module,
		onboarding.Module,
		plans.Module,
		projectevents.Module,
		projects.Module,
		pulse.Module,
		realtime.Module,
		realtimeChanges.Module,
		renders.Module,
		settings.Module,
		storage.Module,
		users.Module,
		workhours.Module,
		workspacepurge.Module,
		workspaces.Module,
		workspacesettings.Module,
	}
}

// serverModules are the modules the API server adds to coreModules: the
// domains whose background jobs only the server runs, the REST middlewares,
// the REST resources (routes) and the REST server itself. The embedded SFU
// is added by Server. Keep each group sorted.
func serverModules() []fx.Option {
	return []fx.Option{
		// Background jobs and their domains
		appversions.Module,
		botviews.Module,
		calendars.Module,
		callnodes.ControlModule,
		callnodes.JobsModule,
		chats.Module,
		connections.Module,
		customemoji.Module,
		domains.Module,
		e2ee.Module,
		erasures.Module,
		exports.Module,
		guests.Module,
		integrations.DirectoryModule,
		integrations.Module,
		saas.Module,
		signin.Module,

		// Middlewares
		appversion.Module,
		authMiddleware.Module,
		cors.Module,
		locale.Module,
		ratelimit.Module,
		saasMiddleware.Module,
		wsMiddleware.Module,

		// Resources (CalDAV, MCP and the OAuth endpoints are served by the REST server too)
		caldav.Module,
		calendarsResource.Module,
		callBotsResource.Module,
		callNodesResource.Module,
		chatsResource.Module,
		documentsResource.Module,
		e2eeResource.Module,
		exportsResource.Module,
		filesResource.Module,
		guestResource.Module,
		guestsResource.Module,
		homeResource.Module,
		identitiesResource.Module,
		integrationsResource.Module,
		licencesResource.Module,
		mcp.Module,
		mfaResource.Module,
		monitoring.Module,
		notificationsResource.Module,
		oauthResource.Module,
		oauthserver.Module,
		plansResource.Module,
		projectGroupsResource.Module,
		projectsResource.Module,
		realtimeResource.Module,
		saasResource.Module,
		sessions.Module,
		settingsResource.Module,
		signinResource.Module,
		storagesResource.Module,
		usersResource.Module,
		validationsResource.Module,
		viaapprest.Module,
		wsResource.Module,

		rest.Module,
	}
}

// initModules are the modules of the init mode, on top of the core ones.
func initModules() []fx.Option {
	return []fx.Option{
		initialization.Module,
		// The server sends the messages and handles them: init lacks some of
		// its handlers (chats...), for which a message it consumed is lost.
		broker.OutboxOnly(),
		// The wizard prompts on the terminal: logs would bury its questions.
		// Its errors still stop it, printed by main.
		fx.Decorate(zap.NewNop),
	}
}
