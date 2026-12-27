package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetIntegrations lists the workspace's integrations, oldest first,
// with how many it may have. It answers whatever switch is off: each
// integration then says it is stopped, and by which.
func (r *Resources) HandleGetIntegrations(ctx context.Context, in ListInput) (route.Response, error) {
	list, err := r.integrations.List(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list integrations: %w", err)
	}
	maxCount, err := r.integrations.Max(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, err
	}
	availability, err := r.availability(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, err
	}
	webhooks, err := r.integrations.Webhooks(ctx, slicesteroid.Map(list, func(i module.Integration) types.IDV7 {
		return i.ID
	}))
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the webhooks: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: ListOutput{
		List: slicesteroid.Map(list, func(i module.Integration) IntegrationOutput {
			return getIntegrationOutput(i, availability, webhookOf(webhooks, i.ID), r.publicURL, locale.GetID(ctx))
		}),
		Count: len(list),
		Max:   maxCount,
	}}, nil
}

// HandleGetIntegration reads an integration of the workspace.
func (r *Resources) HandleGetIntegration(ctx context.Context, in IDInput) (route.Response, error) {
	i, err := r.integrations.Get(ctx, in.WorkspaceID, in.ID)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return r.integrationResponse(ctx, i)
}

// HandlePostPreview fetches and checks a manifest, adding nothing.
func (r *Resources) HandlePostPreview(ctx context.Context, in PreviewInput) (route.Response, error) {
	p, err := r.integrations.Preview(ctx, in.WorkspaceID, in.ManifestURL)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getPreviewOutput(p, locale.GetID(ctx))}, nil
}

// HandlePostIntegration adds an integration, as the admin saw its
// manifest, and gives where to set it up.
func (r *Resources) HandlePostIntegration(ctx context.Context, in AddInput) (route.Response, error) {
	i, err := r.integrations.Add(ctx, module.AddParams{
		Workspace: in.WorkspaceID, ManifestURL: in.ManifestURL, Digest: in.ManifestDigest, Admin: in.Session.User,
	})
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	redirect, err := r.integrations.SetupRedirect(ctx, in.WorkspaceID, i.ID)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: AddOutput{
		Integration:   getIntegrationOutput(i, nil, nil, r.publicURL, locale.GetID(ctx)),
		SetupRedirect: redirect,
	}}, nil
}

// HandlePostApprove approves the update an integration waits for.
func (r *Resources) HandlePostApprove(ctx context.Context, in ApproveInput) (route.Response, error) {
	i, err := r.integrations.Approve(ctx, in.WorkspaceID, in.ID, in.ManifestDigest, in.Session.User)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return r.integrationResponse(ctx, i)
}

// HandlePostSetup gives a new setup redirect, to finish or run again an
// integration's setup.
func (r *Resources) HandlePostSetup(ctx context.Context, in IDInput) (route.Response, error) {
	redirect, err := r.integrations.SetupRedirect(ctx, in.WorkspaceID, in.ID)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: SetupRedirectOutput{SetupRedirect: redirect}}, nil
}

// HandlePostSettings gives where an admin changes an integration's own
// settings.
func (r *Resources) HandlePostSettings(ctx context.Context, in IDInput) (route.Response, error) {
	redirect, err := r.integrations.SettingsRedirect(ctx, in.WorkspaceID, in.ID, in.Session.User)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   SettingsRedirectOutput{SettingsRedirect: redirect},
	}, nil
}

// HandlePostSecret rotates an integration's secret, and gives where to set
// it up again.
func (r *Resources) HandlePostSecret(ctx context.Context, in IDInput) (route.Response, error) {
	redirect, err := r.integrations.RotateSecret(ctx, in.WorkspaceID, in.ID, in.Session.User)
	if err != nil {
		return route.Response{}, integrationError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: SetupRedirectOutput{SetupRedirect: redirect}}, nil
}

// HandleDeleteIntegration removes an integration.
func (r *Resources) HandleDeleteIntegration(ctx context.Context, in IDInput) (http.Header, error) {
	if err := r.integrations.Remove(ctx, in.WorkspaceID, in.ID, in.Session.User); err != nil {
		return nil, integrationError(ctx, err)
	}
	return nil, nil
}

// HandleGetScopes lists the scopes, with what each allows.
func (r *Resources) HandleGetScopes(ctx context.Context, _ ScopesInput) (route.Response, error) {
	loc := locale.Get(ctx)
	return route.Response{StatusCode: http.StatusOK, Response: ScopesListOutput{
		List: slicesteroid.Map(module.Scopes, func(s module.Scope) ScopeOutput {
			return ScopeOutput{Scope: string(s), Description: scopeDescription(loc, s)}
		}),
	}}, nil
}

// RegisterAdminRoutes registers the routes of the workspace's admins, the
// fixed paths first.
func (r *Resources) RegisterAdminRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	off := route.WithResponse(
		http.StatusForbidden,
		&resterrors.Error{},
		loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Integrations are off (IntegrationsOff, its detail naming the switch: instance, plan or workspace), or the workspace has as many as it may (PlanQuota)",
		),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/scopes", r.HandleGetScopes,
		route.WithResponse(http.StatusOK, &ScopesListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Every scope")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the scopes")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The scopes an integration's manifest may ask for, with what each allows, translated: a read and a write per area, a write scope including its read scope.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/preview", r.HandlePostPreview,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &PreviewOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The manifest, checked")),
		off,
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The workspace already has this manifest URL")),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The manifest could not be fetched (ManifestUnreachable) or is invalid (InvalidManifest, its details naming the problems)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Preview an integration")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Fetches and checks an integration's manifest, adding nothing, for an admin to approve: its name, logo, description, scopes and events, and its digest, to send back when adding it.",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGetIntegrations,
		route.WithResponse(
			http.StatusOK,
			&ListOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The integrations"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List integrations")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The workspace's integrations, oldest first, with how many it has and may have. It answers while integrations are off: each one is then stopped, and says which switch.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "", r.HandlePostIntegration,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &AddOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Added: send the admin's browser to setup_redirect")),
		off,
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The workspace already has this manifest URL (Conflict), or the manifest changed since its preview (ManifestChanged)",
			),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The manifest could not be fetched (ManifestUnreachable) or is invalid (InvalidManifest)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add an integration")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds an integration as the admin saw its manifest (its digest): its bot joins the workspace, and the integration waits for its setup. Adding a manifest URL removed earlier brings back the same integration and bot.",
		)),
	)
	r.registerAdminItemRoutes(s)
	r.registerSettingsRoute(s)
	r.registerDeliveryRoutes(s)
}

// registerAdminItemRoutes registers the admin routes of an integration.
func (r *Resources) registerAdminItemRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	notFound := route.WithResponse(http.StatusNotFound, &resterrors.Error{},
		loc.GetD(route.SPECS_DOC_DOMAIN, "No such integration in the workspace"))
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/approve", r.HandlePostApprove,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &IntegrationOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The update applies")),
		notFound,
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"No update waits (Conflict), or another one came since it was shown (ManifestChanged)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Approve an integration's update")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Approves the update an integration waits for, asking for more scopes or events, as the admin saw it (its digest).",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/setup",
		r.HandlePostSetup,
		route.WithResponse(
			http.StatusOK,
			&SetupRedirectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Where to set it up"),
		),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set an integration up")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"A new setup redirect with a new single-use code, to finish an integration's setup or run it again. Its exchange replaces its secret.",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/secret",
		r.HandlePostSecret,
		route.WithResponse(
			http.StatusOK,
			&SetupRedirectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Where to set it up again"),
		),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Rotate an integration's secret")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Drops an integration's secret and tokens at once: it stops until its setup runs again, through the redirect returned.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}", r.HandleGetIntegration,
		route.WithResponse(http.StatusOK, &IntegrationOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The integration")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an integration")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "An integration of the workspace.")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}", r.HandleDeleteIntegration,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Removed")),
		notFound,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove an integration")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Removes an integration: its secret and tokens stop working at once and its bot leaves the workspace; what the bot wrote stays its, shown as a removed bot. Adding its manifest URL again brings both back.",
		)),
	)
}

// registerSettingsRoute registers the route opening an integration's own
// settings.
func (r *Resources) registerSettingsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/settings", r.HandlePostSettings,
		route.WithResponse(http.StatusOK, &SettingsRedirectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Where to change its settings")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such integration in the workspace")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Integrations are off (IntegrationsOff)")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Its manifest has no settings_url, or it is not set up yet")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open an integration's settings")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Where the admin changes the integration's own settings, on its site: its settings_url with a single-use code that tells the integration who they are. Nothing else changes: its secret, tokens and state stay.",
		)),
	)
}

// integrationResponse answers an integration, with its state.
func (r *Resources) integrationResponse(ctx context.Context, i module.Integration) (route.Response, error) {
	availability, err := r.availability(ctx, i.Workspace)
	if err != nil {
		return route.Response{}, err
	}
	webhooks, err := r.integrations.Webhooks(ctx, []types.IDV7{i.ID})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the webhook: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getIntegrationOutput(i, availability, webhookOf(webhooks, i.ID), r.publicURL, locale.GetID(ctx)),
	}, nil
}

// webhookOf is an integration's webhook health; nil when unknown.
func webhookOf(webhooks map[types.IDV7]module.WebhookHealth, id types.IDV7) *module.WebhookHealth {
	h, ok := webhooks[id]
	if !ok {
		return nil
	}
	return &h
}

// availability tells whether integrations are on in the workspace: nil,
// or the error naming the switch off; then whether reading it failed.
func (r *Resources) availability(ctx context.Context, ws types.IDV7) (error, error) {
	err := r.integrations.Availability(ctx, ws)
	if err == nil || errors.Is(err, module.ErrUnavailable) {
		return err, nil
	}
	return nil, fmt.Errorf("failed to read whether integrations are on: %w", err)
}

// integrationError turns an error of integrations into a REST error.
func integrationError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	var unavailable *module.UnavailableError
	var invalid *module.ManifestError
	switch {
	case errors.As(err, &unavailable):
		return resterrors.NewIntegrationsOff(string(unavailable.By))
	case errors.Is(err, module.ErrNoSuchIntegration):
		return resterrors.NewNotFound(loc.Get("no such integration"))
	case errors.Is(err, module.ErrLimit):
		return resterrors.NewPlanQuota(loc.Get("the workspace has as many integrations as it may"))
	case errors.Is(err, module.ErrAlreadyAdded):
		return resterrors.NewConflict(loc.Get("the workspace already has this integration"))
	case errors.Is(err, module.ErrManifestChanged):
		return resterrors.NewManifestChanged()
	case errors.Is(err, module.ErrNoPendingUpdate):
		return resterrors.NewConflict(loc.Get("no update waits for approval"))
	case errors.Is(err, module.ErrNoSettings):
		return resterrors.NewConflict(loc.Get("the integration has no settings page"))
	case errors.Is(err, module.ErrNotSetUp):
		return resterrors.NewConflict(loc.Get("the integration is not set up yet"))
	case errors.Is(err, module.ErrWebhooksNotPaused):
		return resterrors.NewConflict(loc.Get("the integration's webhook is not paused"))
	case errors.As(err, &invalid):
		return resterrors.NewInvalidManifest(invalid.Problems...)
	case errors.Is(err, module.ErrUnreachable):
		return resterrors.NewManifestUnreachable(err.Error())
	default:
		return err
	}
}

// scopeDescription tells what a scope allows, translated.
func scopeDescription(loc i18n.Locale, s module.Scope) string {
	switch s {
	case module.ScopeTasksRead:
		return loc.Get("Read projects, tasks, comments, labels, milestones, sprints and activities")
	case module.ScopeTasksWrite:
		return loc.Get("Create and update tasks, comment, react, move and assign")
	case module.ScopeChatsRead:
		return loc.Get("Read the channels and messages of the chats its bot is in")
	case module.ScopeChatsWrite:
		return loc.Get("Post and reply, react, edit or delete its own messages, and open a direct chat with a person")
	case module.ScopePagesRead:
		return loc.Get("Read pages and folders, their versions and comments")
	case module.ScopePagesWrite:
		return loc.Get(
			"Create pages and folders, save new versions, comment, and choose who has access to the pages and folders it manages",
		)
	case module.ScopeCalendarsRead:
		return loc.Get("Read calendars and their events")
	case module.ScopeCalendarsWrite:
		return loc.Get("Create, update and answer events")
	case module.ScopeFilesRead:
		return loc.Get("Read the workspace's files")
	case module.ScopeFilesWrite:
		return loc.Get("Upload files and delete the ones it uploaded")
	case module.ScopeCallsRead:
		return loc.Get("Join the calls its bot is invited to, and get the audio of the people who accept")
	default:
		return string(s)
	}
}
