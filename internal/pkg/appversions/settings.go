package appversions

import (
	"context"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// SettingsCategory groups the minimum versions of the apps.
const SettingsCategory settings.Key = "apps"

const (
	// SettingDesktopMinVersion is the oldest desktop app the instance
	// takes; none when empty.
	// Setting type: string.
	SettingDesktopMinVersion settings.Key = "desktop_min_version"
	// SettingAndroidMinVersion is the oldest Android app the instance
	// takes; none when empty.
	// Setting type: string.
	SettingAndroidMinVersion settings.Key = "android_min_version"
	// SettingIphoneMinVersion is the oldest iPhone app the instance takes;
	// none when empty.
	// Setting type: string.
	SettingIphoneMinVersion settings.Key = "iphone_min_version"
	// SettingIpadMinVersion is the oldest iPad app the instance takes;
	// none when empty.
	// Setting type: string.
	SettingIpadMinVersion settings.Key = "ipad_min_version"
	// SettingCliMinVersion is the oldest command line app the instance
	// takes; none when empty.
	// Setting type: string.
	SettingCliMinVersion settings.Key = "cli_min_version"
)

// Kinds are the apps that have a minimum version, with their setting. The
// web app has none: the instance serves it itself.
//
//nolint:gochecknoglobals,exhaustive // A fixed table; web and unknown apps have no minimum.
var Kinds = map[auth.ClientKind]settings.Key{
	auth.ClientKindDesktop: SettingDesktopMinVersion,
	auth.ClientKindAndroid: SettingAndroidMinVersion,
	auth.ClientKindIphone:  SettingIphoneMinVersion,
	auth.ClientKindIpad:    SettingIpadMinVersion,
	auth.ClientKindCli:     SettingCliMinVersion,
}

// validateMinVersion takes no minimum, or a version: 1.2.3, an optional v
// first.
func validateMinVersion(_ context.Context, _ *settings.Instance, value any) error {
	if s, _ := value.(string); !ValidMinVersion(s) {
		return i18n.DefaultLocale.Errorf("give a version, such as 1.2.3, or nothing for no minimum")
	}
	return nil
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "App versions"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"The oldest version of each BusyPeople app the instance takes. An app older than its minimum can no longer sign in or use the instance: it asks its user to update it, and its sessions can only sign out. Empty, any version is taken, as long as the server still works with it.",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(
		settings.RegisterParams{
			Key: SettingDesktopMinVersion, Category: SettingsCategory, Default: "", Public: true,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Minimum desktop app version"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The oldest desktop app the instance takes, such as 1.2.3; any version when empty",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Older desktop apps stop working at once, until their users update them",
			),
			Validator: validateMinVersion,
		},
		settings.RegisterParams{
			Key: SettingAndroidMinVersion, Category: SettingsCategory, Default: "", Public: true,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Minimum Android app version"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The oldest Android app the instance takes, such as 1.2.3; any version when empty",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Older Android apps stop working at once, until their users update them",
			),
			Validator: validateMinVersion,
		},
		settings.RegisterParams{
			Key: SettingIphoneMinVersion, Category: SettingsCategory, Default: "", Public: true,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Minimum iPhone app version"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The oldest iPhone app the instance takes, such as 1.2.3; any version when empty",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Older iPhone apps stop working at once, until their users update them",
			),
			Validator: validateMinVersion,
		},
		settings.RegisterParams{
			Key: SettingIpadMinVersion, Category: SettingsCategory, Default: "", Public: true,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Minimum iPad app version"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The oldest iPad app the instance takes, such as 1.2.3; any version when empty",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Older iPad apps stop working at once, until their users update them",
			),
			Validator: validateMinVersion,
		},
		settings.RegisterParams{
			Key: SettingCliMinVersion, Category: SettingsCategory, Default: "", Public: true,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Minimum command line app version"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"The oldest command line app (bp) the instance takes, such as 1.2.3; any version when empty",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Older command line apps stop working at once, until their users update them",
			),
			Validator: validateMinVersion,
		},
	); err != nil {
		panic(err)
	}
}
