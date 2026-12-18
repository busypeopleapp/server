package calendars

import (
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// WorkspaceEnabled turns calendars on for a workspace (on by default). Off,
// nothing of them is available, and nothing is deleted.
const WorkspaceEnabled workspacesettings.Key = "calendars.enabled"

// WorkspaceSync turns on the external sync of calendars for a workspace
// (on by default): CalDAV and .ics feeds. Off, or when the plan does not
// include [SyncPlanFeature], feeds and app passwords cannot be made, and
// the existing ones stop working, kept until it is turned back on.
const WorkspaceSync workspacesettings.Key = "calendars.sync"

// WorkspaceFreeSlotMinutes is the default length, in minutes, of a search
// for a member's next free slot ([Instance.NextFree]): 5 to 1440, a
// multiple of 5.
const WorkspaceFreeSlotMinutes workspacesettings.Key = "calendars.free_slot_minutes"

// PlanFeature is the plan feature of calendars: a workspace whose plan
// does not include it cannot turn them on.
const PlanFeature plans.Feature = "calendars"

// SyncPlanFeature is the plan feature of the external sync of calendars:
// CalDAV and .ics feeds. A workspace whose plan does not include it cannot
// turn [WorkspaceSync] on.
const SyncPlanFeature plans.Feature = "calendars_sync"

func init() {
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calendars"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Personal, shared and project calendars and invitations",
		),
	}, plans.FeatureInfo{
		Key:   SyncPlanFeature,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "External calendar sync"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"CalDAV and .ics feeds of calendars, for calendar apps",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{
		Key:   "calendars",
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Calendars"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Calendars of the workspace: personal, shared and project ones",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(workspacesettings.RegisterParams{
		Key:     WorkspaceEnabled,
		Default: true,
		Feature: PlanFeature,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calendars"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Allow calendars: personal, shared and project ones. Turned off, they are unavailable, and kept until it is turned back on",
		),
	}, workspacesettings.RegisterParams{
		Key:     WorkspaceSync,
		Default: true,
		Feature: SyncPlanFeature,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "External calendar sync"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Allow syncing calendars with calendar apps (CalDAV and .ics feeds). Turned off, feeds and app passwords stop working, and are kept until it is turned back on",
		),
	}, workspacesettings.RegisterParams{
		Key:     WorkspaceFreeSlotMinutes,
		Default: int64(DefaultFreeSlotMinutes),
		Min:     FreeSlotStepMinutes,
		Max:     MaxFreeSlotMinutes,
		Step:    FreeSlotStepMinutes,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Free slot length"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Default length, in minutes, of a search for a member's next free slot: 5 to 1440, a multiple of 5",
		),
	}); err != nil {
		panic(err)
	}
}
