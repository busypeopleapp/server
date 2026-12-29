package integrations

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// SettingsCategory is the instance settings category of integrations.
const SettingsCategory settings.Key = "integrations"

// SettingsEnabled lets the workspaces of the instance add integrations
// (off by default). Off, every integration stops; they stay installed.
const SettingsEnabled settings.Key = "integrations.enabled"

// SettingsCallsRetentionDays is how many days the history of the
// integrations' API calls is kept.
const SettingsCallsRetentionDays settings.Key = "integrations.calls_retention_days"

// SettingsAllowPrivateWebhooks lets webhooks reach private addresses
// (off by default): loopback, private and link-local ranges, for an
// instance whose integrations run in its own network.
const SettingsAllowPrivateWebhooks settings.Key = "integrations.allow_private_webhooks"

// SettingsAllowLocal lets integrations run on the server's machine or its
// network, for developing one (off by default): their manifest, logo,
// setup and webhook URLs may then be plain http, on any address, loopback
// and private ones included.
const SettingsAllowLocal settings.Key = "integrations.allow_local"

// PlanFeature is the plan feature of integrations: a workspace whose plan
// does not include it cannot turn them on.
const PlanFeature plans.Feature = "integrations"

// The plan limits capping the workspace settings of integrations.
const (
	// PlanLimitIntegrations caps [WorkspaceMax].
	PlanLimitIntegrations plans.LimitKey = "integrations"
	// PlanLimitCalls caps [WorkspaceCallsPerMinute].
	PlanLimitCalls plans.LimitKey = "integration_calls"
	// PlanLimitQueue caps [WorkspaceWebhookBacklog].
	PlanLimitQueue plans.LimitKey = "integration_queue"
)

// Workspace settings, in the `integrations` category.
const (
	// WorkspaceEnabled lets the workspace's admins add integrations (off
	// by default). Off, its integrations stop; they stay installed. It
	// reads as off while [SettingsEnabled] is.
	WorkspaceEnabled workspacesettings.Key = "integrations.enabled"
	// WorkspaceMax is the most integrations in the workspace.
	WorkspaceMax workspacesettings.Key = "integrations.max"
	// WorkspaceCallsPerMinute bounds the API calls of each integration in
	// a minute.
	WorkspaceCallsPerMinute workspacesettings.Key = "integrations.calls_per_minute"
	// WorkspaceWebhookBacklog is the most webhook deliveries waiting for
	// each integration; past it, the oldest are dropped.
	WorkspaceWebhookBacklog workspacesettings.Key = "integrations.webhook_backlog"
)

// Defaults and bounds of the workspace settings.
const (
	DefaultMax            = 10
	MaxMax                = 100
	DefaultCallsPerMinute = 600
	MaxCallsPerMinute     = 6000
	DefaultWebhookBacklog = 1000
	MaxWebhookBacklog     = 100000
)

// Default and bound of the calls retention.
const (
	DefaultCallsRetentionDays = 30
	MaxCallsRetentionDays     = 365
)

var errCallsRetention = errors.New("must be from 1 to 365 days")

// registerInstanceSettings registers the instance switch and the calls
// retention.
func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Integrations"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Services run outside the instance that workspaces add as bots, acting through the API",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsEnabled,
		Category: SettingsCategory,
		Default:  false,
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Allow integrations"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Lets the workspaces' admins add integrations. Off, every integration stops; they stay installed and come back when it is on again.",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsCallsRetentionDays,
		Category: SettingsCategory,
		Default:  uint16(DefaultCallsRetentionDays),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Integration calls retention (days)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Number of days the history of the integrations' API calls is kept: 1 to 365",
		),
		Validator: func(_ context.Context, _ *settings.Instance, value any) error {
			if d, _ := value.(uint16); d == 0 || d > MaxCallsRetentionDays {
				return errCallsRetention
			}
			return nil
		},
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsAllowPrivateWebhooks,
		Category: SettingsCategory,
		Default:  false,
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Allow webhooks to private addresses"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Lets the integrations' webhooks reach private, loopback and link-local addresses, for integrations run in the instance's own network. Off, webhooks only go to public addresses.",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsAllowLocal,
		Category: SettingsCategory,
		Default:  false,
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Allow local integrations (development)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"For developing an integration: its manifest, logo, setup and webhook URLs may be plain http, on this machine or any private address. Never turn it on for an instance open to others: any workspace admin could then make the server call its own network.",
		),
	}); err != nil {
		panic(err)
	}
}

// registerPlan registers the plan feature and limits.
func registerPlan() {
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Integrations"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Admins add integrations to the workspace: services acting as bots through the API",
		),
	}); err != nil {
		panic(err)
	}
	for _, l := range []plans.LimitInfo{
		{
			Key:   PlanLimitIntegrations,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Integrations"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Most integrations in a workspace",
			),
		},
		{
			Key:   PlanLimitCalls,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Integration API calls per minute"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Most API calls of each integration in a minute",
			),
		},
		{
			Key:   PlanLimitQueue,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Integration webhook backlog"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Most webhook deliveries waiting for each integration",
			),
		},
	} {
		if err := plans.RegisterLimit(l); err != nil {
			panic(err)
		}
	}
}

// registerWorkspaceSettings registers the workspace switch and limits.
func registerWorkspaceSettings() {
	if err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{
		Key:   "integrations",
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Integrations"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Services added to the workspace as bots, acting through the API",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:     WorkspaceEnabled,
			Default: false,
			// Off by an admin's choice, a SaaS does not turn it on
			// ([Instance.Put]).
			KeepDefault: true,
			Feature:     PlanFeature,
			CapCategory: SettingsCategory,
			CapKey:      SettingsEnabled,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Integrations"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Lets admins add integrations to this workspace. Off, its integrations stop; they stay installed.",
			),
		},
		workspacesettings.RegisterParams{
			Key:       WorkspaceMax,
			Default:   int64(DefaultMax),
			Min:       0,
			Max:       MaxMax,
			PlanLimit: PlanLimitIntegrations,
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Most integrations"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many integrations the workspace may have. Lowered, the ones already added stay.",
			),
		},
		workspacesettings.RegisterParams{
			Key:       WorkspaceCallsPerMinute,
			Default:   int64(DefaultCallsPerMinute),
			Min:       1,
			Max:       MaxCallsPerMinute,
			PlanLimit: PlanLimitCalls,
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "API calls per minute"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many API calls each integration may make in a minute; past it, its calls are refused for a while.",
			),
		},
		workspacesettings.RegisterParams{
			Key:       WorkspaceWebhookBacklog,
			Default:   int64(DefaultWebhookBacklog),
			Min:       1,
			Max:       MaxWebhookBacklog,
			PlanLimit: PlanLimitQueue,
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Webhook backlog"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many webhook deliveries may wait for each integration; past it, the oldest are dropped.",
			),
		},
	); err != nil {
		panic(err)
	}
}

func init() {
	registerInstanceSettings()
	registerPlan()
	registerWorkspaceSettings()
}

// allowLocal tells whether the instance allows local integrations
// ([SettingsAllowLocal]); not when the setting cannot be read.
func (i *Instance) allowLocal(ctx context.Context) bool {
	on, err := i.settings.GetBool(ctx, SettingsCategory, SettingsAllowLocal)
	if err != nil {
		i.logger.Warn("failed to read whether local integrations are allowed", zap.Error(err))
		return false
	}
	return on
}

// webhookReach is where the instance lets webhooks go: anywhere over http
// too with local integrations, any address with private webhooks, else
// public ones only.
func (i *Instance) webhookReach(ctx context.Context) (WebhookReach, error) {
	if i.allowLocal(ctx) {
		return ReachLocal, nil
	}
	private, err := i.settings.GetBool(ctx, SettingsCategory, SettingsAllowPrivateWebhooks)
	if err != nil {
		return ReachPublic, fmt.Errorf("failed to read whether webhooks may reach private addresses: %w", err)
	}
	if private {
		return ReachPrivate, nil
	}
	return ReachPublic, nil
}
