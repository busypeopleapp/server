package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
)

// Module is the fx module for the auth.
var Module = fx.Module("auth",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*settings.Instance), new(*users.Instance), new(*broker.Instance), new(*geoip.Instance)),
	)),
	fx.Invoke(registerHooks),
)

// SettingsCategory is the category for auth settings.
const SettingsCategory settings.Key = "auth"

const (
	// SettingsAuthLongSessionsDuration holds the long sessions TTL duration.
	// Setting type: duration.
	SettingsAuthLongSessionsDuration settings.Key = "long_ttl"
	// SettingsAuthShortSessionsDuration holds the short sessions TTL duration.
	// Setting type: duration.
	SettingsAuthShortSessionsDuration settings.Key = "short_ttl"
	// SettingsOneTimeTokenDuration holds the one time token duration.
	// Setting type: duration.
	SettingsOneTimeTokenDuration settings.Key = "one_time_token_duration"
	// SettingsOneTimeTokenSecret holds the one time token secret.
	// Setting type: string.
	SettingsOneTimeTokenSecret settings.Key = "one_time_token_secret"
	// SettingsJWTSecret holds the JWT tokens signing secret.
	// Setting type: string.
	//nolint:gosec // It's not hardcoded.
	SettingsJWTSecret settings.Key = "jwt_signing_key"
	// SettingsPasswordMinLength holds the minimum length in chars of a password.
	// Setting type: uint8.
	SettingsPasswordMinLength settings.Key = "password.min_length"
	// SettingsPasswordMinEntropyBits holds the minimum entropy bits of a password.
	// 0 disables entropy checks.
	// Setting type: uint16.
	SettingsPasswordMinEntropyBits settings.Key = "password.min_entropy_bits"
	// SettingsPasswordStrongEntropyBits holds the value of entropy bits of a password to be considered strong.
	// Setting type: uint16.
	SettingsPasswordStrongEntropyBits settings.Key = "password.strong_entropy_bits"
	// SettingsPasswordAllowCommon defines if common passwords are allowed.
	// Setting type: bool.
	SettingsPasswordAllowCommon settings.Key = "password.allow_common"
)

// registerHooks wires the auth secret check and session cleaner into the
// application lifecycle.
func registerHooks(lc fx.Lifecycle, i *I) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := i.checkSecrets(ctx); err != nil {
				return fmt.Errorf("failed to check secrets: %w", err)
			}
			i.startCleaner()
			i.startMetrics()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.stopCleaner(ctx)
			return nil
		},
	})
}

//nolint:funlen // Settings init is verbose but simple.
func init() {
	if err := settings.RegisterCategory(
		settings.CategoryRegisterParams{
			Key: SettingsCategory,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_TITLE_CONTEXT,
				"Authentication",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"Authentication and session settings",
			),
		},
	); err != nil {
		panic(err)
	}

	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsAuthLongSessionsDuration,
			Category: SettingsCategory,
			Default:  31 * 24 * 3600 * time.Second, // ~1 month
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Long sessions duration",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Duration of long sessions, when user wants to stay connected",
			),
			Public: true,
		},
		settings.RegisterParams{
			Key:      SettingsAuthShortSessionsDuration,
			Category: SettingsCategory,
			Default:  3600 * time.Second, // 1 hour
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Short sessions duration",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Duration of short sessions, when user doesn't want to stay connected",
			),
		},
		settings.RegisterParams{
			Key:      SettingsOneTimeTokenDuration,
			Category: SettingsCategory,
			Default:  24 * time.Hour,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"One-time token duration",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Duration of one-time tokens in emails, etc.",
			),
			Public: true,
		},
		settings.RegisterParams{
			Key:       SettingsOneTimeTokenSecret,
			Category:  SettingsCategory,
			Default:   "",
			Sensitive: true,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"One-time token secret",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Secret used to generate one-time tokens in emails, etc.",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Changing this value will invalidate all existing one-time tokens",
			),
		},
		settings.RegisterParams{
			Key:       SettingsJWTSecret,
			Category:  SettingsCategory,
			Default:   "",
			Sensitive: true,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"JWT signing secret",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Secret used to generate JWT tokens for sessions (min 256 bits)",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Changing this value will invalidate all existing sessions",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				secret, _ := value.(string)
				if len(secret) < 32 {
					return errors.New("JWT secret must be at least 32 characters long (256 bits)")
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      SettingsPasswordMinLength,
			Category: SettingsCategory,
			Default:  uint8(0),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Password minimum length",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Minimum length, in characters, for a password. 0 for disabling this check.",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"This setting is only present for compatibility with other systems.\nUsing entropy bits is preferable and should be set to 0",
			),
			// Public: password forms hint and check the length before
			// sending.
			Public: true,
		},
		settings.RegisterParams{
			Key:      SettingsPasswordMinEntropyBits,
			Category: SettingsCategory,
			Default:  uint16(50),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Password minimum entropy",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Minimum entropy bits of a password, 0 disables entropy checks",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Setting this to a low value may compromise security",
			),
			Validator: func(ctx context.Context, s *settings.Instance, value any) error {
				strong, err := s.GetUint16(ctx, SettingsCategory, SettingsPasswordStrongEntropyBits)
				if err != nil {
					return fmt.Errorf("failed to get strong entropy bits setting: %w", err)
				}
				minimum, _ := value.(uint16)
				if minimum >= strong {
					return fmt.Errorf(
						"minimum entropy bits must be lower than strong password entropy bits (%d)",
						strong,
					)
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      SettingsPasswordStrongEntropyBits,
			Category: SettingsCategory,
			Default:  uint16(75),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Password strong entropy",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Entropy bits of a password to be considered as a strong password. Should be higher than minimum entropy bits",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Setting this to a low value may compromise security",
			),
			Validator: func(ctx context.Context, s *settings.Instance, value any) error {
				minimum, err := s.GetUint16(ctx, SettingsCategory, SettingsPasswordMinEntropyBits)
				if err != nil {
					return fmt.Errorf("failed to get min entropy bits setting: %w", err)
				}
				if minimum == 0 {
					return nil
				}
				strong, _ := value.(uint16)
				if strong <= minimum {
					return fmt.Errorf(
						"strong password entropy bits must be greater than minimum entropy bits (%d)",
						minimum,
					)
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      SettingsPasswordAllowCommon,
			Category: SettingsCategory,
			Default:  false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Allow common passwords",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Allow users to choose passwords that are commonly used",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Setting this to true may compromise security",
			),
		},
	); err != nil {
		panic(err)
	}
}
