package connections

import (
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

const (
	// SettingOIDC is the instance switch of the OpenID Connect connections
	// (category auth).
	SettingOIDC settings.Key = "methods.oidc"
	// SettingSAML is the instance switch of the SAML connections (category
	// auth).
	SettingSAML settings.Key = "methods.saml"
	// SettingLDAP is the instance switch of the LDAP connections (category
	// auth).
	SettingLDAP settings.Key = "methods.ldap"
	// PlanFeature is the plan feature of the enterprise connections: a
	// workspace whose plan does not include it cannot add or use one.
	PlanFeature plans.Feature = "sso"
	// WorkspacePassword is the workspace setting allowing email and
	// password sign-ins. Off, it reads as on again while no connection of
	// the workspace can sign in ([Instance.PasswordAllowed]).
	WorkspacePassword workspacesettings.Key = workspacesettings.AuthCategory + ".methods.password"
)

func registerSettings() error {
	loc := i18n.DefaultLocale
	if err := settings.Register(settings.RegisterParams{
		Category: auth.SettingsCategory,
		Key:      SettingOIDC,
		Default:  true,
		Title:    loc.GetC(settings.SETTING_TITLE_CONTEXT, "Workspace OpenID Connect sign-in"),
		Description: loc.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Workspace admins can connect their own OpenID Connect identity provider (Entra ID, Okta, Google Workspace, Keycloak...) for their members to sign in with",
		),
	}); err != nil {
		return err
	}
	if err := settings.Register(settings.RegisterParams{
		Category: auth.SettingsCategory,
		Key:      SettingSAML,
		Default:  true,
		Title:    loc.GetC(settings.SETTING_TITLE_CONTEXT, "Workspace SAML sign-in"),
		Description: loc.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Workspace admins can connect their own SAML 2.0 identity provider (ADFS, Entra ID, Okta, Google Workspace, Keycloak...) for their members to sign in with",
		),
	}); err != nil {
		return err
	}
	if err := settings.Register(settings.RegisterParams{
		Category: auth.SettingsCategory,
		Key:      SettingLDAP,
		Default:  true,
		Title:    loc.GetC(settings.SETTING_TITLE_CONTEXT, "Workspace LDAP sign-in"),
		Description: loc.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Workspace admins can connect their own LDAP directory (Active Directory, OpenLDAP...), reachable from the server over TLS, for their members to sign in with their directory password",
		),
	}); err != nil {
		return err
	}
	if err := plans.RegisterFeature(plans.FeatureInfo{
		Key:   PlanFeature,
		Title: loc.GetC(settings.SETTING_TITLE_CONTEXT, "Single sign-on"),
		Description: loc.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members sign in with the workspace's own identity provider",
		),
	}); err != nil {
		return err
	}
	return workspacesettings.Register(workspacesettings.RegisterParams{
		Key:     WorkspacePassword,
		Default: true,
		Title:   loc.GetC(settings.SETTING_TITLE_CONTEXT, "Sign in with email and password"),
		Description: loc.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Members can sign in with their email and password. It can be turned off only by an admin signed in with one of the workspace's identity providers, and comes back on its own while none of them can sign in",
		),
	})
}

func init() {
	if err := registerSettings(); err != nil {
		panic(err)
	}
}
