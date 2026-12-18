package oauth

import (
	"context"
	"errors"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// SettingsCategory is the instance settings category of the OAuth
// authorization server.
const SettingsCategory settings.Key = "oauth"

// Instance settings.
const (
	// SettingsAccessTokenLifetime is how long an access token lasts.
	SettingsAccessTokenLifetime settings.Key = "oauth.access_token_lifetime" //nolint:gosec // a setting key, not a secret
	// SettingsRefreshTokenLifetime is how long a refresh token lasts.
	SettingsRefreshTokenLifetime settings.Key = "oauth.refresh_token_lifetime" //nolint:gosec // a setting key, not a secret
	// SettingsCallsRetentionDays is how many days the calls made with
	// grants are kept.
	SettingsCallsRetentionDays settings.Key = "oauth.calls_retention_days"
)

// Defaults and bounds of the instance settings.
const (
	DefaultAccessTokenLifetime  = time.Hour
	MinAccessTokenLifetime      = 5 * time.Minute
	MaxAccessTokenLifetime      = 24 * time.Hour
	DefaultRefreshTokenLifetime = 30 * 24 * time.Hour
	MinRefreshTokenLifetime     = time.Hour
	MaxRefreshTokenLifetime     = 365 * 24 * time.Hour
	DefaultCallsRetentionDays   = 90
	MaxCallsRetentionDays       = 3650
)

var (
	errAccessTokenLifetime  = errors.New("must be from 5 minutes to 24 hours")
	errRefreshTokenLifetime = errors.New("must be from 1 hour to 365 days")
	errCallsRetention       = errors.New("must be from 1 to 3650 days")
)

// registerInstanceSettings registers the token lifetimes and the calls
// retention.
func registerInstanceSettings() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Connected apps (OAuth)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Tokens of the apps members connect to their workspaces (such as AI assistants through MCP), and the history of their calls",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsAccessTokenLifetime,
			Category: SettingsCategory,
			Default:  DefaultAccessTokenLifetime,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Access token lifetime"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How long a connected app's access token lasts before it is refreshed: 5 minutes to 24 hours",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				if d, _ := value.(time.Duration); d < MinAccessTokenLifetime || d > MaxAccessTokenLifetime {
					return errAccessTokenLifetime
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      SettingsRefreshTokenLifetime,
			Category: SettingsCategory,
			Default:  DefaultRefreshTokenLifetime,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Refresh token lifetime"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How long a connected app stays connected without being used: 1 hour to 365 days",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				if d, _ := value.(time.Duration); d < MinRefreshTokenLifetime || d > MaxRefreshTokenLifetime {
					return errRefreshTokenLifetime
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      SettingsCallsRetentionDays,
			Category: SettingsCategory,
			Default:  uint16(DefaultCallsRetentionDays),
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Calls retention (days)"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Number of days the history of the connected apps' calls is kept: 1 to 3650",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				if d, _ := value.(uint16); d == 0 || d > MaxCallsRetentionDays {
					return errCallsRetention
				}
				return nil
			},
		},
	); err != nil {
		panic(err)
	}
}

func init() {
	registerInstanceSettings()
}
