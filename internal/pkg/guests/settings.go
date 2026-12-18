package guests

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

const (
	// SettingsCategory is the instance settings category of the people
	// invited from outside the workspaces.
	SettingsCategory settings.Key = "guests"
	// SettingsEnabled lets the workspaces of the instance give people from
	// outside access to pages and calls (off by default).
	SettingsEnabled settings.Key = "guests.enabled"
	// SettingsRetentionDays is how many days the data of people from
	// outside the workspaces is kept once what they were invited to is over.
	SettingsRetentionDays settings.Key = "guests.retention_days"
	// SettingsMemberLimit is how many people a member may invite by email
	// in a day.
	SettingsMemberLimit settings.Key = "guests.invitations_per_member"
	// SettingsWorkspaceLimit is how many people the members of a workspace
	// may invite by email in a day, together.
	SettingsWorkspaceLimit settings.Key = "guests.invitations_per_workspace"
)

// PlanFeature is the plan feature of guest access: a workspace whose plan
// does not include it cannot turn it on.
const PlanFeature plans.Feature = "guests"

// Workspace settings, in the `guests` category.
const (
	// WorkspaceEnabled lets members give people from outside access to
	// pages and calls (off by default).
	WorkspaceEnabled workspacesettings.Key = "guests.enabled"
	// WorkspaceInvitationDays is how many days an invitation to a page
	// works.
	WorkspaceInvitationDays workspacesettings.Key = "guests.invitation_days"
)

// Defaults and bounds of the durations, in days.
const (
	DefaultRetentionDays  = 90
	MaxRetentionDays      = 3650
	DefaultInvitationDays = 7
	MaxInvitationDays     = 90
)

// Defaults and bound of the sending limits.
const (
	DefaultMemberLimit    = 100
	DefaultWorkspaceLimit = 500
	MaxLimit              = 100_000
)

var (
	errLimit     = errors.New("must be from 1 to 100000")
	errRetention = errors.New("must be from 1 to 3650 days")
)

// registerInstanceSettings registers the sending limits.
func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "External people"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"People invited by email from outside the workspaces: to events, and to pages and calls when it is allowed",
		),
	}); err != nil {
		panic(err)
	}
	validator := func(_ context.Context, _ *settings.Instance, value any) error {
		if n, _ := value.(uint32); n == 0 || n > MaxLimit {
			return errLimit
		}
		return nil
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsMemberLimit,
		Category: SettingsCategory,
		Default:  uint32(DefaultMemberLimit),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Daily invitations per member"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"How many people from outside the workspace a member may invite by email in a day (UTC): 1 to 100000",
		),
		Validator: validator,
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsWorkspaceLimit,
		Category: SettingsCategory,
		Default:  uint32(DefaultWorkspaceLimit),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Daily invitations per workspace"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"How many people from outside the workspace its members may invite by email in a day (UTC), together: 1 to 100000",
		),
		Validator: validator,
	}); err != nil {
		panic(err)
	}
}

// registerAccessSettings registers the instance switch of guest access,
// its plan feature and the retention.
func registerAccessSettings() {
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsEnabled,
		Category: SettingsCategory,
		Default:  false,
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Allow guest access"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Lets workspaces give people without an account access to the pages and calls they are invited to. Off, they lose it at once; invitations to events are not concerned.",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      SettingsRetentionDays,
		Category: SettingsCategory,
		Default:  uint16(DefaultRetentionDays),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "External people's data retention (days)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Number of days the addresses and answers of people from outside are kept once their event or invitation is over: 1 to 3650",
		),
		Validator: func(_ context.Context, _ *settings.Instance, value any) error {
			if d, _ := value.(uint16); d == 0 || d > MaxRetentionDays {
				return errRetention
			}
			return nil
		},
	}); err != nil {
		panic(err)
	}
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Guest access"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members invite people without an account to read and approve pages, and to join calls",
		),
	}); err != nil {
		panic(err)
	}
}

// registerWorkspaceSettings registers the workspace switch and the
// duration of its invitations.
func registerWorkspaceSettings() {
	if err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{
		Key:   "guests",
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Guest access"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"People from outside the workspace, invited to pages and calls",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:         WorkspaceEnabled,
			Default:     false,
			Feature:     PlanFeature,
			CapCategory: SettingsCategory,
			CapKey:      SettingsEnabled,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Guest access"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Lets members invite people without an account, by email, to the pages they manage and to calls. Off, guests lose access at once.",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceInvitationDays,
			Default: int64(DefaultInvitationDays),
			Min:     1,
			Max:     MaxInvitationDays,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page invitations last (days)"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many days an invitation to a page works: 1 to 90. Invitations already sent keep theirs.",
			),
		},
	); err != nil {
		panic(err)
	}
}

func init() {
	registerInstanceSettings()
	registerAccessSettings()
	registerWorkspaceSettings()
}
