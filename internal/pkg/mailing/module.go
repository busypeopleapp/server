// Package mailing handles outgoing email delivery through SMTP.
package mailing

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/validators"
)

// Module is the fx module for the mailing.
var Module = fx.Module("mailing",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*broker.Instance),
			new(*settings.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
		),
	)),
	fx.Invoke(registerHooks),
	health.Register(newHealthCheck),
)

const settingsCategory settings.Key = "mailing"

const (
	// settingsEnabled defines whether mailing is enabled.
	// Setting type: bool.
	settingsEnabled settings.Key = "enabled"
	// settingsFromAddress is the sender email address.
	// Setting type: string.
	settingsFromAddress settings.Key = "from.address"
	// settingsFromName is the sender display name.
	// Setting type: string.
	settingsFromName settings.Key = "from.name"
	// settingsHelpLinks adds to every email a link to the page of the
	// documentation about it.
	// Setting type: bool.
	settingsHelpLinks settings.Key = "help_links"
	// settingsLegalText is the line at the bottom of every email telling who
	// sends it; none when empty.
	// Setting type: string.
	settingsLegalText settings.Key = "legal_text"
	// settingsOutboxMaxRetries is how many times to retry a failed email.
	// Setting type: uint8.
	settingsOutboxMaxRetries settings.Key = "outbox.retry"
	// settingsOutboxVolume is how many emails per batch.
	// Setting type: uint32.
	settingsOutboxVolume settings.Key = "outbox.volume"
	// settingsSMTPAddress is the SMTP server address.
	// Setting type: string.
	settingsSMTPAddress settings.Key = "smtp.address"
	// settingsSMTPDebug enables debug logging for the SMTP client.
	// Setting type: bool.
	settingsSMTPDebug settings.Key = "smtp.debug"
	// settingsSMTPLocalname is the hostname sent with the HELO command.
	// Setting type: string.
	settingsSMTPLocalname settings.Key = "smtp.localname"
	// settingsSMTPPassword is the SMTP server password.
	// Setting type: string.
	settingsSMTPPassword settings.Key = "smtp.password"
	// settingsSMTPPort is the SMTP server port.
	// Setting type: uint16.
	settingsSMTPPort settings.Key = "smtp.port"
	// settingsSMTPSSL forces an SSL connection for SMTP.
	// Setting type: bool.
	settingsSMTPSSL settings.Key = "smtp.ssl"
	// settingsSMTPSSLNoVerify skips SSL certificate verification.
	// Setting type: bool.
	settingsSMTPSSLNoVerify settings.Key = "smtp.sslnoverify"
	// settingsSMTPUser is the SMTP server user.
	// Setting type: string.
	settingsSMTPUser settings.Key = "smtp.user"
)

// registerHooks wires the mailer client and settings-reload subscription into
// the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := i.resetClient(ctx); err != nil {
				return fmt.Errorf("failed to initialize mailer: %w", err)
			}
			i.startMetrics()
			i.start(ctx)
			return i.broker.RegisterHandler(
				"reload mailing on settings update",
				broker.ChannelSettings,
				messages.TypeSettingUpdated,
				func(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
					msg, err := messages.FromEnvelope[*messages.SettingUpdated](env)
					if err != nil {
						return err
					}
					if !strings.HasPrefix(msg.Key, "mailing.") {
						return nil
					}
					i.logger.Debug("setting updated, reloading mailer", zap.String("key", msg.Key))
					if err = i.resetClient(ctx); err != nil {
						i.logger.Warn("failed to reset mailer after settings update", zap.Error(err))
					}
					return nil
				},
			)
		},
		OnStop: func(ctx context.Context) error {
			i.stop(ctx)
			i.broker.UnregisterHandler(
				"reload mailing on settings update",
				broker.ChannelSettings,
				messages.TypeSettingUpdated,
			)
			return nil
		},
	})
}

//nolint:funlen // It's long because there are many settings.
func init() {
	if err := settings.RegisterCategory(
		settings.CategoryRegisterParams{
			Key: settingsCategory,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_TITLE_CONTEXT,
				"Mailing",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"Email delivery and SMTP settings",
			),
		},
	); err != nil {
		panic(err)
	}

	if err := settings.Register(
		settings.RegisterParams{
			Key:      settingsEnabled,
			Category: settingsCategory,
			Default:  false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Mailing enabled",
			),
			Public: true,
			Validator: func(ctx context.Context, s *settings.Instance, value any) error {
				enabled, _ := value.(bool)
				if !enabled {
					return nil
				}
				hostname, err := s.GetString(ctx, settingsCategory, settingsSMTPAddress)
				if err != nil {
					return i18n.DefaultLocale.Errorf("failed to get smtp server address: %w", err)
				}
				if hostname == "" {
					return i18n.DefaultLocale.Errorf("smtp server address must be set to enable mailing")
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      settingsSMTPAddress,
			Category: settingsCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP server address",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"SMTP server address, may be a hostname or an IP (v4 or V6)",
			),
			Validator: func(ctx context.Context, _ *settings.Instance, value any) error {
				addr, _ := value.(string)
				if addr == "" {
					return nil
				}
				return validators.IsIPOrResolvableHost(ctx, addr)
			},
		},
		settings.RegisterParams{
			Key:      settingsSMTPPort,
			Category: settingsCategory,
			Default:  uint16(587),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP server port",
			),
			Min: uint16(1),
		},
		settings.RegisterParams{
			Key:      settingsSMTPUser,
			Category: settingsCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP username",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Username used for authentication",
			),
		},
		settings.RegisterParams{
			Key:      settingsSMTPPassword,
			Category: settingsCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP password",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"SMTP server password",
			),
			Sensitive: true,
		},
		settings.RegisterParams{
			Key:      settingsSMTPLocalname,
			Category: settingsCategory,
			Default:  "localhost",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP local hostname",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Hostname sent to the SMTP server with the HELO command",
			),
		},
		settings.RegisterParams{
			Key:      settingsSMTPSSL,
			Category: settingsCategory,
			Default:  false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP force SSL",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Force an SSL connection for SMTP",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Should be false in most cases since the authentication mechanism should use the STARTTLS extension instead",
			),
		},
		settings.RegisterParams{
			Key:      settingsSMTPSSLNoVerify,
			Category: settingsCategory,
			Default:  false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP skip SSL verify",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Skip the verification of the SMTP server's SSL certificate",
			),
			Warning: i18n.DefaultLocale.GetC(
				settings.SETTING_WARNING_CONTEXT,
				"Should be false in most cases since it makes the SSL connection vulnerable",
			),
		},
		settings.RegisterParams{
			Key:      settingsFromAddress,
			Category: settingsCategory,
			Default:  "noreply@dev.busypeople.email",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Sender email address",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Mail address used as sender for outgoing emails",
			),
		},
		settings.RegisterParams{
			Key:      settingsFromName,
			Category: settingsCategory,
			Default:  "BusyPeople",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Sender display name",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Name used as sender for outgoing emails",
			),
		},
		settings.RegisterParams{
			Key:      settingsLegalText,
			Category: settingsCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Legal text",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Line at the bottom of every email, such as the name and address of the organization that sends it. The same in every language; left out when empty.",
			),
		},
		settings.RegisterParams{
			Key:      settingsHelpLinks,
			Category: settingsCategory,
			Default:  true,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Help links",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Add to every email a link to the page of the BusyPeople documentation about it",
			),
		},
		settings.RegisterParams{
			Key:      settingsOutboxVolume,
			Category: settingsCategory,
			Default:  uint32(100),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Outbox batch size",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many emails can be sent in one batch of the outbox (every 10 seconds)",
			),
			Min: uint32(1),
		},
		settings.RegisterParams{
			Key:      settingsOutboxMaxRetries,
			Category: settingsCategory,
			Default:  uint8(0),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Outbox max retries",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How many times should mailer try to resend an email if it fails (0 = no retry)",
			),
		},
		settings.RegisterParams{
			Key:      settingsSMTPDebug,
			Category: settingsCategory,
			Default:  false,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"SMTP debug logging",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Enable debug logging for the SMTP client",
			),
		},
	); err != nil {
		panic(err)
	}
}
