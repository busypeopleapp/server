package mfa

import (
	"context"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Instance settings of the `auth` category.
const (
	// SettingsCategory is the instance settings category of the second
	// factors, the authentication one. Taking it from the auth package
	// also makes its init, which registers the category, run first.
	SettingsCategory = auth.SettingsCategory
	// SettingTOTP lets users add an authenticator app as second factor.
	SettingTOTP settings.Key = "mfa_totp"
	// SettingWebAuthn lets users add a security key or a passkey as second
	// factor.
	SettingWebAuthn settings.Key = "mfa_webauthn"
	// SettingRequiredForInstanceAdmins makes the instance admin routes
	// refuse a session that did not pass a second factor.
	SettingRequiredForInstanceAdmins settings.Key = "mfa_required_for_instance_admins"
	// SettingTrustDaysMax caps how long workspaces let browsers skip the
	// second factor; 0 turns trusted browsers off.
	SettingTrustDaysMax settings.Key = "mfa_trust_days_max"
)

// Workspace settings of the `auth` category.
const (
	// WorkspaceRequired makes the workspace refuse a session that did not
	// pass a second factor, whatever its sign-in method.
	WorkspaceRequired workspacesettings.Key = workspacesettings.AuthCategory + ".mfa_required"
	// WorkspaceTrustDays is how long a browser trusted after a second
	// factor skips it, in days; 0 turns trusted browsers off.
	WorkspaceTrustDays workspacesettings.Key = workspacesettings.AuthCategory + ".mfa_trust_days"
)

// defaultTrustDays is the default of the trust days, and of their cap.
const defaultTrustDays = 30

// maxTrustDays is the highest cap of the trust days.
const maxTrustDays = 365

// validateTrustDaysMax keeps the cap of the trust days between 0 and
// [maxTrustDays].
func validateTrustDaysMax(_ context.Context, _ *settings.Instance, value any) error {
	if days, _ := value.(int64); days < 0 || days > maxTrustDays {
		return i18n.DefaultLocale.Errorf("trusted browsers last between 0 and 365 days")
	}
	return nil
}

func init() {
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingTOTP,
			Category: SettingsCategory,
			Default:  true,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Authenticator apps"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Users can add an authenticator app (TOTP) as second factor",
			),
			Public: true,
		},
		settings.RegisterParams{
			Key:      SettingWebAuthn,
			Category: SettingsCategory,
			Default:  true,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Security keys and passkeys"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Users can add a security key or a passkey (WebAuthn) as second factor",
			),
			Public: true,
		},
		settings.RegisterParams{
			Key:      SettingRequiredForInstanceAdmins,
			Category: SettingsCategory,
			Default:  false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Second factor for instance administrators",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Instance administration requires a session that passed a second factor. You need a second factor of your own to turn it on",
			),
		},
		settings.RegisterParams{
			Key:      SettingTrustDaysMax,
			Category: SettingsCategory,
			Default:  int64(defaultTrustDays),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Trusted browsers, at most"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many days workspaces can let a trusted browser skip the second factor, at most; 0 turns trusted browsers off",
			),
			Validator: validateTrustDaysMax,
		},
	); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(workspacesettings.RegisterParams{
		Key:     WorkspaceRequired,
		Default: false,
		Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Require a second factor"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members must pass a second factor to use the workspace; those who have none must add one at their next sign-in. You need a second factor of your own to turn it on",
		),
	}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(workspacesettings.RegisterParams{
		Key:         WorkspaceTrustDays,
		Default:     int64(defaultTrustDays),
		Min:         0,
		CapCategory: SettingsCategory,
		CapKey:      SettingTrustDaysMax,
		Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Trusted browsers"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"How many days a browser members trust skips the second factor; 0 turns trusted browsers off",
		),
	}); err != nil {
		panic(err)
	}
}
