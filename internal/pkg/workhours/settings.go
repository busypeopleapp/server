package workhours

import (
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Workspace settings of working hours.
const (
	// WorkspaceTimeZone is the IANA time zone of the workspace: the one its
	// working hours are in. UTC chosen on purpose is stored, unlike the
	// default ([Instance.LocationOr] tells them apart).
	WorkspaceTimeZone workspacesettings.Key = workspacesettings.GeneralCategory + ".time_zone"
	// WorkspaceRestrictCalendar refuses calendar events outside working
	// hours (but events over several days).
	WorkspaceRestrictCalendar workspacesettings.Key = "workhours.restrict_calendar"
	// WorkspaceRestrictCalls refuses starting or joining calls outside
	// working hours.
	WorkspaceRestrictCalls workspacesettings.Key = "workhours.restrict_calls"
	// WorkspaceRestrictChat refuses writing in chats outside working hours.
	WorkspaceRestrictChat workspacesettings.Key = "workhours.restrict_chat"
)

// normalizeTimeZone accepts a known IANA time zone.
func normalizeTimeZone(v string) (string, bool) {
	if v == "" || v == "Local" {
		return "", false
	}
	if _, err := time.LoadLocation(v); err != nil {
		return "", false
	}
	return v, true
}

func init() {
	if err := workspacesettings.RegisterCategory(
		workspacesettings.CategoryInfo{
			Key:   "workhours",
			Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Working hours"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"What members cannot do outside the workspace's working hours",
			),
		},
	); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:         WorkspaceTimeZone,
			Default:     "UTC",
			KeepDefault: true,
			Normalize:   normalizeTimeZone,
			Format:      workspacesettings.FormatTimeZone,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Time zone"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"IANA time zone of the workspace, its working hours are in (e.g. Europe/Paris)",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceRestrictCalendar,
			Default: false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Block calendar events outside working hours",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Refuse calendar events outside working hours, but those over several days and all-day ones, except for the exempt members",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceRestrictCalls,
			Default: false,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Block calls outside working hours"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Refuse starting or joining calls outside working hours, except for the exempt members; calls going on are not ended",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceRestrictChat,
			Default: false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Block chat messages outside working hours",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Refuse writing in chats outside working hours (messages, edits, deletions, reactions, polls, pins), except for the exempt members; reading stays open",
			),
		},
	); err != nil {
		panic(err)
	}
}
